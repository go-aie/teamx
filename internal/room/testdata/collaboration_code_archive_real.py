"""P4 code workflow scenario for the existing archive acceptance driver.

Only public HTTP and the archive's real agents write business state. Native CLI
creates disposable requirements and independently verifies final remote facts.
"""
import json
import re
import time
import subprocess
from pathlib import Path


def run(g):
    q, out, api, native, report, save = (g[k] for k in ('q','out','api','native','report','save'))
    caller, epoch, source_auth = g['caller'], g['epoch'], g['source_identity']
    q['marker']=out.name
    folder='p4code'
    native('--json','repo','create',q['repo'])
    report['baseline']=next(b['changeset'] for b in native('--json','--repo',q['repo'],'branch','ls')['branches'] if b['name']=='main')

    def create(name, kind, body, parent=None):
        args=['--json','--repo',q['repo'],'issue','create','P4 '+name,'--kind',kind,'--body',body,'--idempotency-key',out.name+'-'+name]
        if parent: args+=['--parent',parent]
        n=native(*args)['number'];g['created'].append(n);return n

    q['epic']=create('epic','epic','Disposable P4 code workflow. Lead: wait for operator stage instructions. Never finish or merge another stage automatically. Two parallel leaves then final integration; alpha requires formal rework.')
    common=' Work only in your original prepared Workspace and branch; do NOT switch, sync, clone, access peers or inspect credentials. Use tools list and tools skill ENTRY for the granted Scion tool. Never execute scn directly in shell. Commit only named paths with --author "TeamX Acceptance <acceptance@teamx.local>". Use managed collaboration publish, review and delivery; read scoped --help. For every collaboration mutation pass --id STABLE_ID as a CLI flag, not JSON. Read exact Assignment status, preserve baseline and dependencies, publication_id and the COMPLETE review_snapshot in delivery. Capture current status and mutation in the same shell call to use a fresh revision. First checkpoint a plan without branch/commit. Author tests must actually pass. Do NOT claim, close, submit or merge native tasks. After formal request_changes retain the same Assignment, base, Membership and Review, publish revised code and submit supersedes_delivery_id with a new exact commit. Stop after saving delivery.'
    q['tasks']=[]
    for name in ('alpha','beta','integration'):
        if name=='integration':
            body=f'Your prepared baseline ALREADY contains both exact merged dependency results. Do not cherry-pick or replace the baseline. Verify {folder}/alpha.py and beta.py exist, with value() returning ALPHA_V2 and BETA. Add {folder}/test_integration.py using unittest and imports of alpha/beta, asserting both values. Run python3 -B -m unittest discover -s {folder} -v. Commit only the new test; preserve required versions.'
        else:
            expected=name.upper()
            body=f'Implement {folder}/{name}.py with value() returning "{expected}" and {folder}/test_{name}.py using unittest to assert that exact value. Run python3 -B -m unittest discover -s {folder} -p test_{name}.py -v. Commit exactly these two files. If formally asked to rework alpha, change the implementation AND its test to ALPHA_V2, rerun the same unittest and publish a new version on the original Review.'
        q['tasks'].append(create(name,'task',body+common,q['epic']))
    for dep in q['tasks'][:2]:native('--json','--repo',q['repo'],'issue','dep','add',q['tasks'][2],'--blocked-by',dep)
    options=api('/v1/collaboration/options',{'service_epoch':epoch,'caller':caller,**q['source']})
    access={'space_id':options['space_id'],'platform_id':q['account_id'],'platform_version':q['account_version']}
    repo={'provider':'scion','instance':q['origin'],'repository_id':q['repo']}
    task=lambda n:{'provider':'scion','instance':q['origin'],'scope':q['repo'],'native_id':str(n)}
    original=api('/v1/send',{**source_auth,'client_message_id':'p4-source-authorize','text':f'Authorize isolated P4 collaboration for Epic #{q["epic"]} in {q["repo"]}. Create its unique Epic branch, dispatch two parallel leaves, publish and Review, formally rework alpha, independently verify author and merge results, merge leaves into Epic and final integration into main, and close completed tasks through the managed owner. No deployment. Lead must wait for my individual stage messages.'})
    selection={'source_seq':original['seq'],'name':q['marker'],'root':task(q['epic']),'integration':task(q['tasks'][2]),'platform_id':q['account_id'],'platform_version':q['account_version'],'max_parallel_workers':2,'code_policy':{'version':1,'bindings':{'task_binding':{'provider':'scion','instance':q['origin'],'scope':q['repo'],'access':access},'repository_binding':{'repository':repo,'kind':'scion','access':access},'review_binding':{'provider':'scion','instance':q['origin'],'scope':q['repo'],'repository':repo,'access':access}},'target':{'repository':repo,'name':'main'},'epic':{'repository':repo,'name':'epics/p4'},'task_branch_prefix':'tasks/p4/','strategy':'merge_commit','authorization':{'source':q['source'],'source_seq':original['seq'],'human_id':q['operator'],'create_epic':True,'merge_epic':True,'merge_final':True}}}
    prompt='Execute the authorized launch now via the normal CLI. Do not implement code yourself. Save the following exact JSON to a private input file, run "$TEAMX_CLI" collaboration plan --input FILE and then launch --id p4-archive-launch --input FILE. If workspace_running, reuse the SAME launch ID/input. Stop after dispatch_enabled; no further business actions.\n'+json.dumps(selection)
    api('/v1/send',{**source_auth,'client_message_id':'p4-source-launch','text':prompt})
    source_members=api('/v1/member/list',source_auth)['members']
    source_agent=source_members[0]
    api('/v1/member/run',{**source_auth,'agent_id':source_agent['agent_id'],'membership_id':source_agent['membership_id']})
    deadline=time.monotonic()+240
    while True:
        rooms=api('/v1/rooms')['rooms']; matches=[r for r in rooms if r['name']==q['marker']]
        if matches and matches[0].get('service'):break
        assert time.monotonic()<deadline,'source model did not create linked code collaboration';time.sleep(.5)
    room=matches[0];identity={k:room[k] for k in ('room_id','room_instance')};report['room']=identity
    save('created-room.json',room);save('scenario.json',q)
    auth={'service_epoch':epoch,'caller':caller,**identity}
    view=lambda:api('/v1/collaboration/view',auth)
    deadline=time.monotonic()+100
    while True:
        v=view()
        if v.get('scope') and v['control'].get('dispatch_enabled'):break
        assert time.monotonic()<deadline,'source model did not finish original launch';time.sleep(.5)
    service_auth={**next(r for r in api('/v1/rooms')['rooms'] if r['room_id']==identity['room_id'])['service'],'caller':caller}
    lead=v['scope']['lead']
    def pause_lead():
        api('/v1/member/pause',{**service_auth,'agent_id':lead['agent_id'],'membership_id':lead['membership_id'],'cancel':True})
    pause_lead()
    deadline=time.monotonic()+90
    while True:
        running=[]
        for a in view()['assignments']:
            p=out/'data/rooms'/identity['room_id']/'agents'/a['worker']['membership_id']/'agent.json'
            if p.exists() and json.loads(p.read_text()).get('turn',{}).get('status')=='running':running.append(a['id'])
        if len(running)>=2:report['overlapping_original_turns']=running;break
        assert time.monotonic()<deadline,'two actual archive worker turns did not overlap';time.sleep(.1)

    def execution(task_no):
        return next((e for e in view().get('executions',[]) if e['assignment']['task']['native_id']==str(task_no)),None)
    def wait(task_no, predicate, description, seconds=600):
        deadline=time.monotonic()+seconds
        while True:
            e=execution(task_no)
            if e and predicate(e):return e
            assert not e or not e.get('error'), 'execution error: '+str(e and e.get('error'))
            assert time.monotonic()<deadline,description
            time.sleep(.5)
    def instruct(text, name):
        api('/v1/send',{**service_auth,'client_message_id':'p4-lead-'+name,'text':text})
        api('/v1/member/run',{**service_auth,'agent_id':lead['agent_id'],'membership_id':lead['membership_id']})
    verification='You MUST actually verify independently in YOUR OWN Workspace, never a peer directory. Use tools list for the bound Scion entry, then tools run ENTRY switch --detach FULL_IMMUTABLE_VERSION. Confirm rev-parse HEAD equals that full version, then run the named python3 unittest command in your own Workspace. Native switch may require --detach FULL_VERSION. Do not clone, access server data or use direct scn. Read scoped collaboration help and status. Each acceptance must use exact delivery_id/delivery_digest, decision, subject and checks: required=true, source=independent_execution, executor=agent:YOUR_AGENT_ID/YOUR_MEMBERSHIP, commit=EXACT_TESTED_VERSION, result=passed, description and evidence of your real check. Supply resolutions for every original unverified item. Capture latest status and write in SAME shell call so revision is fresh. Every mutation needs --id STABLE_ID as a CLI flag; on definite not_applied correction use a corrected new intent, on unknown STOP and tell operator. Save actual command output in your own legal directory OUTSIDE the Scion tracked copy, so subsequent switch sees a clean tree. '
    first=wait(q['tasks'][0],lambda e:e['phase']=='delivery_ready','alpha delivery did not arrive')
    report['original_alpha']=first;save('report.json',report)
    assignment=first['assignment']['id']
    instruct(f'For Assignment {assignment} ONLY: '+verification+f'Run python3 -B -m unittest discover -s {folder} -p test_alpha.py -v on the exact author Review head. Save author-subject ready_for_review, finish action=submit using that acceptance, then save accepted author conclusion. NOW formally request_changes with kind=rework, that delivery_id/acceptance_id and summary="Change alpha implementation and its unittest from ALPHA to ALPHA_V2; rerun tests and update the SAME Review with a superseding delivery." Do NOT merge or complete yet; stop after saving request_changes.','rework')
    revised=wait(q['tasks'][0],lambda e:e['phase']=='delivery_ready' and e.get('delivery_id')!=first['delivery_id'],'formal rework delivery did not arrive')
    pause_lead()
    assert revised['assignment']==first['assignment'] and revised['baseline']==first['baseline']
    assert revised['delivery']['review_snapshot']['review']==first['delivery']['review_snapshot']['review']
    assert revised['delivery']['commit']!=first['delivery']['commit']
    old_ready=next(a['id'] for a in revised['acceptances'] if a['decision']=='ready_for_review')
    try:
        api('/v1/collaboration/finish',{**auth,'assignment_id':assignment,'operation_id':'p4-stale-verdict','action':'submit','delivery_id':revised['delivery_id'],'acceptance_id':old_ready})
        raise AssertionError('old verdict accepted after rework')
    except g['urllib'].error.HTTPError as error:
        assert error.code == 409
        refusal=report['last_http_error']['result']
        assert refusal.get('reason')=='acceptance_stale' and refusal.get('outcome')=='not_applied'
    report['rework_same_assignment_review']=True

    for i,task_no in enumerate(q['tasks']):
        e=wait(task_no,lambda e:e['phase']=='delivery_ready','author delivery missing')
        a=e['assignment']['id']
        check=f'python3 -B -m unittest discover -s {folder} '+('-p test_alpha.py ' if i==0 else '-p test_beta.py ' if i==1 else '')+'-v'
        text=f'Process ONLY Assignment {a}, task #{task_no}, through the complete authorized code workflow. '+verification+f'Author check: {check}. For final integration confirm both dependency results are already present and ALPHA_V2/BETA tests pass. Save subject={{stage:author,snapshot:EXACT_DELIVERY_REVIEW_SNAPSHOT,version:SNAPSHOT_HEAD}} ready_for_review, then finish submit citing that acceptance. Save accepted author conclusion after handoff, then managed merge citing it. Do NOT confuse author acceptance with result acceptance. Read code_merges receipt; actually detach YOUR copy at the EXACT actual merge result and run {check} again. Save accepted subject={{stage:merge_result,snapshot:ORIGINAL_MERGE_RECEIPT_SNAPSHOT,version:EXACT_MERGE_RESULT,merge_request_id:ORIGINAL_MERGE_ID}}, same delivery identity/digest and real independent result checks. Then finish close_completed citing THAT result acceptance. Read code_completion and local_settled to confirm. Preserve original IDs/receipts. Do not process another task; stop after this one is completed.'
        instruct(text,'complete-'+str(i))
        done=wait(task_no,lambda e:e['phase']=='completed' and e['local_settled'],'managed result acceptance/completion did not settle')
        pause_lead()
        assert done['code_completion']['source_completed'] and done['code_merges'][-1]['receipt']['state']=='merged'
        report['results'].append(done);save('report.json',report)
    final=report['results'][-1]['code_merges'][-1]['receipt']['result']['id']
    checkout=out/'independent-final'
    native('clone',q['origin']+'/'+q['repo'],checkout,'--ref','main')
    state=json.loads((checkout/'.scion/state.json').read_text());assert state['base']==final and state.get('head') is None
    p=subprocess.run(['python3','-B','-m','unittest','discover','-s',folder,'-v'],cwd=checkout,capture_output=True,timeout=30)
    (out/'independent-final.log').write_bytes(p.stdout+p.stderr)
    count=re.search(rb'Ran (\d+) tests?',p.stderr)
    assert p.returncode==0 and count and int(count.group(1))>=3 and b'OK' in p.stderr, 'independent final unittest suite failed or omitted required coverage'
    report['independent_test_count']=int(count.group(1))
    assert native('--json','--repo',q['repo'],'issue','show',q['epic'])['state']=='open'
    report['independent_final_version']=final
    g['browser']('code-delivery')
    # Preserve completed business state across a real process restart. No
    # control/merge/close or model turn is replayed for this read-only proof.
    g['process'].send_signal(g['signal'].SIGTERM);g['process'].wait(60)
    server_env={k:v for k,v in g['os'].environ.items() if not k.startswith(('TEAMX_','DSH_','SCION_'))}
    process=subprocess.Popen([str(g['release']/'bin/teamx'),'serve','--config',q['config'],'--merge-window','0s'],cwd=out,env=server_env,stdout=subprocess.PIPE,stderr=(out/'restart.log').open('wb'))
    g['process']=process
    with g['selectors'].DefaultSelector() as selector:
        selector.register(process.stdout,g['selectors'].EVENT_READ);assert selector.select(45)
        ready=json.loads(process.stdout.readline())
    g['base'],g['ready']=ready['endpoint'],ready
    restart_auth={'service_epoch':ready['service_epoch'],'caller':caller,**identity}
    restored=api('/v1/collaboration/view',restart_auth)
    assert len(restored['executions'])==3 and all(e['phase']=='completed' and e['local_settled'] for e in restored['executions'])
    assert {e['delivery_id'] for e in restored['executions']}=={e['delivery_id'] for e in report['results']}
    report['restart_retained_completed_receipts']=True
    save('restart-view.json',restored)
