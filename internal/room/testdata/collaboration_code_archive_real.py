"""P4 code workflow scenario for the existing archive acceptance driver.

Only public HTTP and the archive's real agents write business state. Native CLI
creates disposable requirements and independently verifies final remote facts.
"""
import json
import re
import time
import subprocess
from pathlib import Path


def check_integration_inputs(execution, results, count=2):
    # Task-source delivery identity and repository merge containment are two
    # distinct contracts. Neither can substitute for the other.
    key=lambda value:json.dumps(value,sort_keys=True)
    expected={key(result['assignment']['task']):result['delivery']['commit'] for result in results}
    dependencies=execution.get('dependencies',[])
    assert len(results)==len(expected)==len(dependencies)==count and {key(d['task']):d['commit'] for d in dependencies}==expected,'integration source delivery versions changed'
    required=execution.get('code_preparation',{}).get('required',[])
    merged={key(result['code_merges'][-1]['receipt']['result']) for result in results}
    assert len(required)==count and {key(version) for version in required}==merged,'integration preparation omitted exact merged results'


def run(g):
    q, out, api, native, report, save = (g[k] for k in ('q','out','api','native','report','save'))
    simplified = q.get('agent_simplification', False)
    report['agent_simplification'] = simplified
    caller, epoch, source_auth = g['caller'], g['epoch'], g['source_identity']
    q['marker']=out.name
    folder='p4code'
    native('--json','repo','create',q['repo'])
    report['baseline']=next(b['changeset'] for b in native('--json','--repo',q['repo'],'branch','ls')['branches'] if b['name']=='main')

    def create(name, kind, body, parent=None):
        args=['--json','--repo',q['repo'],'issue','create','P4 '+name,'--kind',kind,'--body',body,'--idempotency-key',out.name+'-'+name]
        if parent: args+=['--parent',parent]
        n=native(*args)['number'];g['created'].append(n);return n

    q['epic']=create('epic','epic','Disposable P4 code workflow. Lead: wait for operator stage instructions by ENDING your current turn; never sleep, use wait_agent or poll while waiting. Never finish or merge another stage automatically. Two parallel leaves then final integration; alpha requires formal rework.')
    common=' Work only in your original prepared Workspace and branch; do NOT switch, sync, clone, access peers or inspect credentials. Use tools list and tools skill ENTRY for the granted Scion tool. Never execute scn directly in shell. Commit only named paths with --author "TeamX Acceptance <acceptance@teamx.local>". Use managed collaboration publish, review and delivery; read scoped --help. For every collaboration mutation pass --id STABLE_ID as a CLI flag, not JSON. Read exact Assignment status, preserve baseline and dependencies, publication_id and the COMPLETE review_snapshot in delivery. Capture current status and mutation in the same shell call to use a fresh revision. First checkpoint a plan without branch/commit. Author tests must actually pass. Do NOT claim, close, submit or merge native tasks. After formal request_changes retain the same Assignment, base, Membership and Review, publish revised code and submit supersedes_delivery_id with a new exact commit. Stop after saving delivery.'
    if simplified:
        common=common.replace('tools skill ENTRY', 'tools skill ENTRY --topic managed-code').replace('preserve baseline and dependencies, publication_id and the COMPLETE review_snapshot in delivery', 'publish with only publish.expected_head=FULL_ACTUAL_COMMIT; deliver with publication_id, review_request_id=EXACT_SAVED_TEAMX_REVIEW_OPERATION_ID, actual commit and your author evidence; the host restores the original baseline, branch, dependencies and Review snapshot')
        common+=' Before delivery, send one directed progress message to the frozen Lead with collaboration message, target={"kind":"lead"}, your exact Assignment and stable ID. Do not supply target Membership. Reuse already known exact tool entry and guidance.'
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
    if simplified:
        # Explicit final authorization remains the original human's. The normal
        # compact launch must derive the same policy without a preparatory plan.
        selection={'source_seq':original['seq'],'name':q['marker'],'task_url':q['origin']+'/'+q['repo']+'/issues/'+str(q['epic']),'integration_id':str(q['tasks'][2])}
        prompt='Execute the authorized launch now through the normal CLI using this exact input and stable ID s4-archive-launch. Read launch --help if needed. After dispatch_enabled send the returned exact Room link to this source conversation and end; do not poll, plan, truncate the receipt or wait for workers.\n'+json.dumps(selection)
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
        api('/v1/member/pause',{**service_auth,'agent_id':lead['agent_id'],'membership_id':lead['membership_id'],'cancel':not simplified})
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
    def settle_lead():
        # Pause scheduling without cancelling the original turn/Session.
        # In particular, publication precedes turn completion: do not inject a
        # human answer while the original question turn can still act on it.
        pause_lead()
        deadline=time.monotonic()+180
        while True:
            members=api('/v1/member/list',service_auth)['members']
            member=next(m for m in members if m['membership_id']==lead['membership_id'])
            execution=member.get('execution',{})
            if execution.get('paused') and not execution.get('active') and not execution.get('stopping'):return
            assert time.monotonic()<deadline,'original Lead turn did not settle before the next stage'
            time.sleep(.5)
    def instruct(text, name):
        if simplified:settle_lead()
        api('/v1/send',{**service_auth,'client_message_id':'p4-lead-'+name,'text':text})
        api('/v1/member/run',{**service_auth,'agent_id':lead['agent_id'],'membership_id':lead['membership_id']})
    verification='You MUST actually verify independently in YOUR OWN Workspace, never a peer directory. Use tools list for the bound Scion entry, then tools run ENTRY switch --detach FULL_IMMUTABLE_VERSION. Confirm rev-parse HEAD equals that full version, then run the named python3 unittest command in your own Workspace. Native switch may require --detach FULL_VERSION. Do not clone, access server data or use direct scn. Read scoped collaboration help and status. Each acceptance must use exact delivery_id/delivery_digest, decision, subject and checks: required=true, source=independent_execution, executor=agent:YOUR_AGENT_ID/YOUR_MEMBERSHIP, commit=EXACT_TESTED_VERSION, result=passed, description and evidence of your real check. Supply resolutions for every original unverified item. Capture latest status and write in SAME shell call so revision is fresh. Every mutation needs --id STABLE_ID as a CLI flag; on definite not_applied correction use a corrected new intent, on unknown STOP and tell operator. Save actual command output in your own legal directory OUTSIDE the Scion tracked copy, so subsequent switch sees a clean tree. '
    if simplified:verification=verification.replace('executor=agent:YOUR_AGENT_ID/YOUR_MEMBERSHIP, ', '')
    first=wait(q['tasks'][0],lambda e:e['phase']=='delivery_ready','alpha delivery did not arrive')
    report['original_alpha']=first;save('report.json',report)
    assignment=first['assignment']['id']
    if simplified:
        # A real published original question and authenticated human answer are
        # part of this journey, rather than replacing them with a saved fixture.
        question='S4 decision: should alpha retain compatibility or change to ALPHA_V2?'
        instruct(f'For Assignment {assignment} ONLY, save this original question with collaboration question and your actual current_turn: {question} Then question_read and publish_question using ONLY its returned question_ref and this Assignment, preserving the original owner. Do not perform acceptance, rework or merge yet. End after publication; wait for the actual human reply.','question')
        deadline=time.monotonic()+180
        while True:
            messages=api('/v1/read',{**service_auth,'mode':'all'})['messages']
            notices=[m for m in messages if m['author']['id']==lead['agent_id'] and m.get('client_message_id','').startswith('followup-') and m['text']==question]
            if notices:break
            assert time.monotonic()<deadline,'original question was not published';time.sleep(.5)
        assert len(notices)==1,'duplicate original question notice'
        settle_lead()
        answer=api('/v1/send',{**service_auth,'client_message_id':'s4-human-answer','reply_to':notices[0]['seq'],'text':'Decision: change both alpha implementation and its unittest to ALPHA_V2 through formal request_changes, keeping the original responsibility and Review. This answer records the decision only. Wait for the separate operator author-verification, review-handoff and rework stages before making technical mutations.'})
        report['original_question_answer']={'notice_seq':notices[0]['seq'],'answer_seq':answer['seq']}
        verification+=' Send the exact worker a directed message with target={kind:assignment,id:EXACT_ASSIGNMENT}; this message alone must not reopen delivery. For ordinary author checks use subject={stage:author,review_request_id:EXACT_SAVED_REVIEW_OPERATION_ID,commit:ACTUAL_CHECKED_FULL_COMMIT}; omit executor only for your own independent_execution. Do not copy snapshot/version; a target_input=true check still requires the complete actually checked subject. '
    if simplified:
        instruct(f'For Assignment {assignment} ONLY: '+verification+f'Read the original question by question_ref and confirm the saved actual human answer. Independently run python3 -B -m unittest discover -s {folder} -p test_alpha.py -v on the exact INITIAL author Review head. Save ONLY ready_for_review for delivery {first["delivery_id"]}, then end. Do not submit, accept, request_changes or merge in this stage.','initial-ready')
        checked=wait(q['tasks'][0],lambda e:any(a['decision']=='ready_for_review' and a['delivery_id']==first['delivery_id'] for a in e.get('acceptances',[])),'initial independent author conclusion missing',240)
        old_ready=next(a['id'] for a in checked['acceptances'] if a['decision']=='ready_for_review' and a['delivery_id']==first['delivery_id'])
        instruct(f'For Assignment {assignment} and delivery {first["delivery_id"]} ONLY: finish action=submit citing saved ready_for_review {old_ready}. Then save the accepted AUTHOR conclusion from that actual independent check, using the same exact checked commit and ordinary compact author subject. Stop after accepted. No rework, merge or completion in this stage.','initial-handoff')
        handed=wait(q['tasks'][0],lambda e:any(a['decision']=='accepted' and a['delivery_id']==first['delivery_id'] for a in e.get('acceptances',[])),'initial review handoff/accepted conclusion missing',240)
        accepted=next(a['id'] for a in handed['acceptances'] if a['decision']=='accepted' and a['delivery_id']==first['delivery_id'])
        instruct(f'For Assignment {assignment} ONLY: formally request_changes kind=rework, delivery_id={first["delivery_id"]}, acceptance_id={accepted}, summary="Change alpha implementation and its unittest from ALPHA to ALPHA_V2; rerun tests and update the SAME Review with a superseding delivery, retaining original responsibility, Membership and baseline." Do not merge or complete; end after saving the original rework request.','rework')
    else:
        instruct(f'For Assignment {assignment} ONLY: '+verification+f'Run python3 -B -m unittest discover -s {folder} -p test_alpha.py -v on the exact author Review head. Save author-subject ready_for_review, finish action=submit using that acceptance, then save accepted author conclusion. NOW formally request_changes with kind=rework, that delivery_id/acceptance_id and summary="Change alpha implementation and its unittest from ALPHA to ALPHA_V2; rerun tests and update the SAME Review with a superseding delivery." Do NOT merge or complete yet; stop after saving request_changes.','rework')
    revised=wait(q['tasks'][0],lambda e:e['phase']=='delivery_ready' and e.get('delivery_id')!=first['delivery_id'],'formal rework delivery did not arrive')
    pause_lead()
    assert revised['assignment']==first['assignment'] and revised['baseline']==first['baseline']
    assert revised['delivery']['review_snapshot']['review']==first['delivery']['review_snapshot']['review']
    assert revised['delivery']['commit']!=first['delivery']['commit']
    if not simplified:old_ready=next(a['id'] for a in revised['acceptances'] if a['decision']=='ready_for_review')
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
        if simplified and i==2:
            report['integration_inputs']={'dependencies':e.get('dependencies',[]),'code_preparation':e.get('code_preparation',{})}
            check_integration_inputs(e,report['results'])
            # Compact startup deliberately retains the separate original-human
            # final-target grant. Never infer it from the Lead's conclusion.
            api('/v1/collaboration/control',{**auth,'assignment_id':a,'operation_id':'s4-authorize-final','expected_revision':e['revision'],'action':'authorize_final','source_seq':original['seq']})
        check=f'python3 -B -m unittest discover -s {folder} '+('-p test_alpha.py ' if i==0 else '-p test_beta.py ' if i==1 else '')+'-v'
        text=f'Process ONLY Assignment {a}, task #{task_no}, through the complete authorized code workflow. '+verification+f'Author check: {check}. For final integration confirm both dependency results are already present and ALPHA_V2/BETA tests pass. Save subject={{stage:author,snapshot:EXACT_DELIVERY_REVIEW_SNAPSHOT,version:SNAPSHOT_HEAD}} ready_for_review, then finish submit citing that acceptance. Save accepted author conclusion after handoff, then managed merge citing it. Do NOT confuse author acceptance with result acceptance. Read code_merges receipt; actually detach YOUR copy at the EXACT actual merge result and run {check} again. Save accepted subject={{stage:merge_result,snapshot:ORIGINAL_MERGE_RECEIPT_SNAPSHOT,version:EXACT_MERGE_RESULT,merge_request_id:ORIGINAL_MERGE_ID}}, same delivery identity/digest and real independent result checks. Then finish close_completed citing THAT result acceptance. Read code_completion and local_settled to confirm. Preserve original IDs/receipts. Do not process another task; stop after this one is completed.'
        if simplified:
            text=text.replace('subject={stage:author,snapshot:EXACT_DELIVERY_REVIEW_SNAPSHOT,version:SNAPSHOT_HEAD}', 'subject={stage:author,review_request_id:EXACT_SAVED_REVIEW_OPERATION_ID,commit:ACTUAL_CHECKED_FULL_COMMIT}').replace('subject={stage:merge_result,snapshot:ORIGINAL_MERGE_RECEIPT_SNAPSHOT,version:EXACT_MERGE_RESULT,merge_request_id:ORIGINAL_MERGE_ID}', 'subject={stage:merge_result,merge_request_id:ORIGINAL_MERGE_ID,commit:EXACT_CHECKED_MERGE_RESULT}')
            if i==2:
                text+=' The original human has ALREADY saved authorize_final operation s4-authorize-final for this exact Assignment and main target. Read the complete status.final_authorization and merge --help; the saved bounded grant is effective while the Definition stays merge_final=false. Use that existing grant, do not request another authorization or retarget.'
            if i==0:
                text+=' Original-operation recovery check: after saving ready_for_review, retry that EXACT acceptance once with the SAME ID, original revision, decision, checks, resolutions and summary, but use its saved COMPLETE subject snapshot/version instead of review_request_id/commit. Confirm the returned acceptance is the same original one. Do not refresh revision, substitute a current snapshot or create another conclusion for this recovery check.'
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
