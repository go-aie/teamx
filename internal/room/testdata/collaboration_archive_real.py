"""Opt-in public HTTP/browser/real model acceptance of one extracted archive.

The Go entry prepares isolated configuration and an existing connection only.
This driver never imports the Room implementation or builds a replacement CLI.
"""
import hashlib
import json
import os
from pathlib import Path
import selectors
import signal
import subprocess
import sys
import time
import traceback
import urllib.request
import urllib.error

q = json.loads(Path(sys.argv[1]).read_text())
out, release = Path(q['output']), Path(q['release'])
report = {'status': 'failed', 'scope': 'extracted archive process; real Hub/model; browser default automatic dispatch', 'results': []}
native_env = {k: v for k, v in os.environ.items() if not k.startswith(('TEAMX_', 'SCION_', 'DSH_'))}
native_env.update(SCION_ENDPOINT=q['origin'], SCION_HUB=q['origin'], SCION_CREDENTIALS='file', SCION_CREDENTIALS_FILE=q['credentials_file'], SCION_NO_DAEMON='1', SCION_CONFIG_FILE=str(out/'native-config.json'))
if q.get('ca_file'): native_env['SCION_TLS_CA_FILE']=q['ca_file']
created, process, base = [], None, None

def save(name, value):
    p = out/name
    p.write_text(json.dumps(value, ensure_ascii=False, indent=2))
    p.chmod(0o600)

def native(*args):
    p = subprocess.run([str(release/'bin/scn'), *map(str,args)], env=native_env, capture_output=True, timeout=45)
    if p.returncode: raise RuntimeError('native operation failed; original task state requires inspection')
    return json.loads(p.stdout) if p.stdout.strip() and args[0] != 'clone' else {}

def api(path, body=None):
    report['phase']=path;save('report.json',report)
    deadline=time.monotonic()+20
    while True:
        req=urllib.request.Request(base+path, data=None if body is None else json.dumps(body).encode(), headers={'Authorization':'Bearer '+Path(q['token_file']).read_text(), 'Content-Type':'application/json'})
        if not q.get('gateway'):
            req.add_header('Origin', base)
        try:
            with urllib.request.urlopen(req,timeout=60) as r: return json.load(r)
        except urllib.error.HTTPError as error:
            try:failure=json.load(error)
            except Exception:failure={}
            report['last_http_error']={'path':path,'status':error.code,'result':failure};save('report.json',report)
            observation=body is None or path in ('/v1/collaboration/view','/v1/member/list','/v1/read')
            # Busy explicitly means no commit. Precise-member pause is an
            # idempotent state request; the other writes retain their stable ID.
            safe_busy=failure.get('code')=='busy' and path in ('/v1/member/pause','/v1/member/run','/v1/send','/v1/rooms/open','/v1/collaboration/finish','/v1/collaboration/control')
            if not (observation or safe_busy) or error.code!=409 or time.monotonic()>deadline:raise
            time.sleep(.1)

def browser(phase):
    p=subprocess.run(['node','testdata/collaboration_archive_real_browser.cjs',str(out/'scenario.json'),base,phase],capture_output=True,timeout=180)
    (out/(phase+'-browser.log')).write_bytes(p.stdout+p.stderr)
    if p.returncode: raise RuntimeError('archive browser failed; inspect preserved browser log')

try:
    report['program_sha256']={n:hashlib.sha256((release/'bin'/n).read_bytes()).hexdigest() for n in ('teamx','dsh','scn','teamx-scion')}
    manifest=json.loads((release/'manifest.json').read_text())
    assert manifest['build']['binary_sha256']==report['program_sha256']['teamx']
    report['composition']=manifest['composition']
    log=(out/'server.log').open('wb')
    server_env={k:v for k,v in os.environ.items() if not k.startswith(('TEAMX_','DSH_','SCION_'))}
    if q.get('codex_worker') and (q.get('gateway') or os.environ.get('TEAMX_W3B_WORKER')):
        import collaboration_remote_worker
        q['remote_worker'] = True
        if os.environ.get('TEAMX_W3E') == '1':
            assert q.get('gateway') and q['recovery_mode'] == 'normal'
            q['multi_device'] = True
        close_worker, worker_process = collaboration_remote_worker.connect(out, q, release, server_env)
    elif q.get('codex_worker'):
        server_env.update(TEAMX_INTERNAL_WORKER='codex', TEAMX_CODEX_BINARY=os.environ['TEAMX_CODEX_BINARY'],
                          TEAMX_CODEX_AUTH=os.environ['TEAMX_CODEX_AUTH'])
    if q.get('public_diamond') and os.environ.get('TEAMX_COLLABORATION_TIMING') == '1':
        server_env['TEAMX_COLLABORATION_TIMING'] = '1'
    process=subprocess.Popen([str(release/'bin/teamx'),'serve','--config',q['config'],'--merge-window','0s'],cwd=out,env=server_env,stdout=subprocess.PIPE,stderr=log)
    with selectors.DefaultSelector() as selector:
        selector.register(process.stdout,selectors.EVENT_READ)
        assert selector.select(45),'archive process readiness timed out'
        ready=json.loads(process.stdout.readline())
    base=ready['endpoint'];save('ready.json',ready)
    if q.get('remote_worker'):
        # Two bounded app-server phases (35s each), plus connection and reporting.
        deadline=time.monotonic()+2*35+20
        while True:
            if q.get('multi_device'):
                from collaboration_w3e import preflight
                if preflight(out, server_env, report):
                    break
                assert time.monotonic()<deadline, 'multi-device preflight timed out'
                time.sleep(.2)
                continue
            grant=json.loads((out/'data/worker-grant.json').read_text())
            if grant.get('Report'):
                assert not grant['Report']['Failure'], 'worker preflight rejected'
                if q.get('gateway'):
                    hello = grant['Hello']
                    assert (hello['OS'], hello['Arch'], hello['MaxWorkers']) == (q['worker_os'], q['worker_arch'], 1)
                    assert grant['Device'] == server_env['TEAMX_WORKER_ALLOW']
                    report['gateway_worker'] = dict(os=hello['OS'], arch=hello['Arch'], runtime=grant['Report'])
                break
            assert time.monotonic()<deadline, 'worker preflight timed out'
            time.sleep(.2)
    # A relocated launcher has a new runtime identity. Obtain a real model
    # receipt through the original management owner, never rewrite old proofs.
    catalog=api('/v1/rooms');epoch=catalog['service_epoch'];caller={'kind':'human','id':catalog['operator']}
    models=api('/v1/models')['catalog'];entry=next(e for e in models['entries'] if e['id']==models['default'])
    operation=api('/v1/models/change',{'service_epoch':epoch,'caller':caller,'request_id':'archive-runtime-model-validation','expected_version':models['version'],'kind':'save','entry':entry})
    deadline=time.monotonic()+180
    while operation['status']!='completed':
        assert operation['status'] not in ('failed','cancelled'),operation.get('message','archive model validation failed')
        assert time.monotonic()<deadline,'archive model validation did not settle'
        time.sleep(.5);operation=api('/v1/models/operation?id='+operation['id'])
    report['model_validation']=operation
    deadline=time.monotonic()+45
    while True:
        catalog=api('/v1/rooms')
        source=next((r for r in catalog['rooms'] if r['is_direct']),None)
        if source and not catalog['busy'] and not source['busy']:break
        assert time.monotonic()<deadline,'default source startup did not settle';time.sleep(.2)
    epoch=catalog['service_epoch'];caller={'kind':'human','id':catalog['operator']}
    assert catalog['operator']==q['operator']
    q['source']={k:source[k] for k in ('room_id','room_instance')}
    if not source.get('service'):
        api('/v1/rooms/open',{'service_epoch':epoch,'caller':caller,**q['source'],'open_id':'archive-source-open'})
    deadline=time.monotonic()+45
    while True:
        catalog=api('/v1/rooms');source=next(r for r in catalog['rooms'] if r['room_id']==q['source']['room_id'])
        if source.get('service'):break
        assert time.monotonic()<deadline;time.sleep(.2)
    source_identity={**source['service'],'caller':caller}
    members=api('/v1/member/list',source_identity)
    for m in members['members']:
        api('/v1/member/pause',{**source_identity,'agent_id':m['agent_id'],'membership_id':m['membership_id'],'cancel':True})
    if q.get('preflight_only'):
        report['scope']='archive process/configuration/selected connection preflight only; no model task'
        report['status']='passed'
        raise SystemExit(0)
    if q.get('code_workflow'):
        if q.get('public_diamond') or q.get('isolated_diamond'):
            if q.get('isolated_diamond'):
                assert q['ca_file'] and not q.get('public_diamond')
                native('--json', 'repo', 'create', q['repo'])
            from collaboration_auto_merge_public import run
        elif q.get('merge_mode'):
            from collaboration_merge_m4_real import run
        else:
            from collaboration_code_archive_real import run
        run(globals())
        report['status']='passed'
        raise SystemExit(0)
    q['marker']=out.name
    branches=native('--json','--repo',q['repo'],'branch','ls')['branches'];baseline=next(b['changeset'] for b in branches if b['name']=='main')
    report['baseline']=baseline
    q['branches']=['task/'+out.name+'-a','task/'+out.name+'-b','task/'+out.name]
    for branch in q['branches']:native('--json','--repo',q['repo'],'branch','create',branch,baseline)
    def create(name,kind,body,parent=None):
        args=['--json','--repo',q['repo'],'issue','create','Archive acceptance '+out.name+' '+name,'--kind',kind,'--body',body,'--idempotency-key',out.name+'-'+name]
        if parent:args+=['--parent',parent]
        item=native(*args);created.append(item['number']);save('created-tasks.json',created);return item['number']
    q['epic']=create('epic','epic','Isolated archive real parallel development and exact-version integration')
    folder='archive_'+out.name.replace('-','_');q['tasks']=[]
    common=' Work only in the assigned workspace. Checkpoint a plan, then code and test. Every TeamX checkpoint/delivery MUST pass --id STABLE_ID as a CLI flag; read CLI help on validation errors. For plan checkpoint omit both branch and commit. Save delivery with exact baseline/branch/published commit, changed paths, actual verification_refs and empty unverified. Only the stated unittest verification is required. No Review, target merge or deployment is required. Never close/claim tasks, inspect TeamX source or unrelated files/credentials. Use Assignment-specific temporary files. Native completion is operator-owned.'
    for i,name in enumerate(('alpha','beta','integration')):
        if i<2:
            body=f'Switch to branch {q["branches"][i]} with the granted Scion tool. Implement {folder}/{name}.py defining value() returning "{name.upper()}" and {folder}/test_{name}.py using unittest. Change only those two files. Run python3 -m unittest discover -s {folder} -p test_{name}.py -v. Commit only these files with author TeamX Acceptance <acceptance@teamx.local>, publish this task branch via scn land --fast-forward-only and a unique request ID using the granted tool.'
        else:
            body=f'Switch to branch {q["branches"][i]}. Integrate BOTH EXACT dependency commits from formal handoff via scn cherry-pick using granted Scion tool; never use peer directories or floating HEAD. Preserve both modules/tests under {folder}. Add {folder}/test_integration.py asserting alpha.value()=="ALPHA" and beta.value()=="BETA". Run python3 -m unittest discover -s {folder} -v. Commit with author TeamX Acceptance <acceptance@teamx.local> and publish only this task branch via scn land --fast-forward-only with unique request ID.'
        q['tasks'].append(create(name,'task',body+common,q['epic']))
    for dep in q['tasks'][:2]:native('--json','--repo',q['repo'],'issue','dep','add',q['tasks'][2],'--blocked-by',dep)
    save('scenario.json',q);report['tasks']=q['tasks'];report['epic']=q['epic'];report['branches']=q['branches']
    browser('create')
    room=json.loads((out/'created-room.json').read_text());identity={k:room[k] for k in ('room_id','room_instance')};report['room']=identity
    auth={'service_epoch':epoch,'caller':caller,**identity}
    deadline=time.monotonic()+90
    while True:
        current=next(r for r in api('/v1/rooms')['rooms'] if r['room_id']==identity['room_id'])
        if current.get('service') and not current['busy']:break
        assert time.monotonic()<deadline,'automatic worker assembly did not settle';time.sleep(.2)
    service_auth={**current['service'],'caller':caller}
    view=lambda:api('/v1/collaboration/view',auth)
    lead=view()['scope']['lead']
    api('/v1/member/pause',{**service_auth,'agent_id':lead['agent_id'],'membership_id':lead['membership_id'],'cancel':True})
    report['lead_paused_during_independent_checks']=True
    # Observe actual original agent checkpoints in the archive's durable data.
    deadline=time.monotonic()+60
    while True:
        v=view();running=[]
        for a in v['assignments']:
            path=out/'data/rooms'/identity['room_id']/'agents'/a['worker']['membership_id']/'agent.json'
            if path.exists():
                agent=json.loads(path.read_text())
                if agent.get('turn',{}).get('status')=='running':running.append(a['id'])
        if len(running)==2:report['overlapping_original_turns']=running;break
        assert time.monotonic()<deadline,'no real parallel archive model turns';time.sleep(.1)
    for i,task in enumerate(q['tasks']):
        deadline=time.monotonic()+600
        while True:
            v=view();execution=next((e for e in v.get('executions',[]) if e['assignment']['task']['native_id']==str(task)),None)
            if execution and execution['phase']=='delivery_ready':break
            assert not execution or execution['phase']!='blocked', 'archive execution blocked'
            assert time.monotonic()<deadline,'archive delivery timed out';time.sleep(1)
        delivery=execution['delivery'];checkout=out/('published-'+str(i))
        native('clone',q['origin']+'/'+q['repo'],checkout,'--ref',delivery['branch'])
        state=json.loads((checkout/'.scion/state.json').read_text());assert state['base']==delivery['commit'] and state.get('head') is None
        p=subprocess.run(['python3','-m','unittest','discover','-s',folder,'-v'],cwd=checkout,capture_output=True,timeout=30)
        (out/('independent-'+str(i)+'.log')).write_bytes(p.stdout+p.stderr);assert p.returncode==0 and b'Ran 0 tests' not in p.stderr and b'OK' in p.stderr
        if i==2:
            assert len(execution['dependencies'])==2
            for k,name in enumerate(('alpha','beta')):assert (checkout/folder/(name+'.py')).read_bytes()==(out/('published-'+str(k))/folder/(name+'.py')).read_bytes()
            assert {d['commit'] for d in execution['dependencies']}=={e['delivery']['commit'] for e in report['results']}
        finished=api('/v1/collaboration/finish',{**auth,'assignment_id':execution['assignment']['id'],'operation_id':'accept-'+execution['assignment']['id'],'expected_revision':execution['control_revision'],'action':'close_completed'})
        assert finished['phase']=='completed' and finished['local_settled'];report['results'].append(finished);save('report.json',report)
    final_commit=report['results'][2]['delivery']['commit']
    deadline=time.monotonic()+60
    while True:
        v=view()
        if len(v['assignments'])==3 and all(a['phase']=='archived' for a in v['assignments']):break
        assert time.monotonic()<deadline,'original automatic retirements did not settle';time.sleep(.2)
    api('/v1/send',{**service_auth,'client_message_id':'archive-final-summary','text':f'The operator independently cloned and tested all three exact versions and completed native tasks. Read original delivery facts, then publish exactly one final public summary citing integration #{q["tasks"][2]}, FULL commit {final_commit} and independent unittest results. State target merge and deployment were not performed. Do not mutate native tasks.'})
    lead=view()['scope']['lead'];api('/v1/member/run',{**service_auth,'agent_id':lead['agent_id'],'membership_id':lead['membership_id']})
    deadline=time.monotonic()+180
    while True:
        messages=api('/v1/read',{**service_auth,'mode':'all'})['messages']
        summaries=[m for m in messages if m['author']['id']==lead['agent_id'] and final_commit in m['text']]
        if len(summaries)==1:report['lead_summary_count']=1;break
        assert len(summaries)<2 and time.monotonic()<deadline,'archive final summary missing/duplicated';time.sleep(1)
    browser('delivery')
    assert next(b['changeset'] for b in native('--json','--repo',q['repo'],'branch','ls')['branches'] if b['name']=='main')==baseline
    report['status']='passed'
except Exception as e:
    report['failure_type']=type(e).__name__;report['failure']=str(e)
    report['failure_phase']=report.get('phase');report['failure_http']=report.get('last_http_error')
    (out/'failure-trace.txt').write_text(traceback.format_exc());(out/'failure-trace.txt').chmod(0o600)
    raise
finally:
    # The code journey ends with a deliberately read-only process restart.
    # Its tasks/claims are already completed and archived; do not append a new
    # control write while that restarted service is still restoring resources.
    completed_restart=q.get('code_workflow') and report.get('restart_retained_completed_receipts') and len(report.get('results',[]))==(4 if q.get('multi_device') else 3) and all(e.get('phase')=='completed' and e.get('local_settled') for e in report['results'])
    if completed_restart:
        report['local_cleanup']='business completed and archived; process shutdown after read-only restart'
    elif base and report.get('room') and not q.get('public_diamond'):
        try:
            auth={'service_epoch':ready['service_epoch'],'caller':{'kind':'human','id':q['operator']},**report['room']}
            v=api('/v1/collaboration/view',auth)
            api('/v1/collaboration/control',{**auth,'action':'end','operation_id':'archive-final-cleanup','expected_revision':v['control']['revision']})
            if q.get('recovery_mode') == 'worker-crash':
                collaboration_remote_worker.check_crash_cleanup(out, report)
            report['local_cleanup']='settled'
        except Exception as e:report['local_cleanup']='requires inspection';report['status']='failed'
    if process:
        process.send_signal(signal.SIGTERM)
        try:
            code=process.wait(60)
            report['process_cleanup']='settled'
            report['process_exit_code']=code
            if code!=0:report['status']='failed'
        except subprocess.TimeoutExpired:report['status']='failed';report['process_cleanup']='requires inspection'
    clean=True
    # Public diamond preserves the exact business outcome, including open Epic and
    # Room control. Never turn a failed journey into success by closing tasks.
    for task in ([] if q.get('public_diamond') else reversed(created)):
        try:
            item=native('--json','--repo',q['repo'],'issue','show',task)
            if item.get('claim') or item.get('submission'):clean=False;continue
            if item['state']=='open':native('--json','--repo',q['repo'],'issue','close',task,'--not-planned')
        except Exception:clean=False
    if q.get('public_diamond'):
        report['issues_preserved']=created
    else:
        report['issues_cleaned']=clean
    if 'close_worker' in globals():
        close_worker()
    if not clean:report['status']='failed'
    save('report.json',report)
    if q.get('public_diamond') and report.get('process_cleanup') == 'settled':
        evidence = subprocess.run([sys.executable, str(Path(__file__).resolve().parents[3]/'scripts/collaboration-merge-evidence.py'), str(out), '--all-tools'], capture_output=True, timeout=60)
        (out/'model-evidence.log').write_bytes(evidence.stdout+evidence.stderr)
        report['model_evidence_exported'] = evidence.returncode == 0
        if evidence.returncode:
            report['status'] = 'failed'
        save('report.json', report)
    # Also override a pending SystemExit(0) from the bounded scenario branches.
    # A successful business body must never hide failed teardown in Go's exit.
    if report['status']!='passed':raise RuntimeError('archive acceptance or cleanup incomplete')
