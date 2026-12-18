"""M4 on one extracted archive: real workers, Lead, Hub and human UI.

The driver creates requirements, sends human instructions and observes. It never
writes delivery, acceptance, handoff, merge or completion on behalf of an agent.
"""
import json
import os
import re
import signal
import subprocess
import time
from pathlib import Path

import collaboration_codex_evidence as worker

from collaboration_code_archive_real import check_integration_inputs


def check_service_reviewed(e):
    """Join original receipts by ID, including the distinct post-merge check."""
    delivery = e['delivery_id']
    assert len(e['code_merges']) == 1
    merge = e['code_merges'][0]
    assert merge['delivery_id'] == delivery and merge['basis']['actor'] == 'verifier'
    finishes = list(e['finish_receipts'].values())
    assert sorted(f['action'] for f in finishes) == ['close_completed', 'submit']
    by_action = {f['action']: f for f in finishes}
    for f in finishes:
        assert f['done'] and f['native_started'] and not f['by']
        assert f['basis']['actor'] == 'service' and f['delivery_id'] == delivery
    assert by_action['close_completed']['result_verified']
    verdicts = {a['id']: a for a in e['acceptances']}
    ready = verdicts[by_action['submit']['acceptance_id']]
    author = verdicts[merge['acceptance_id']]
    result = verdicts[by_action['close_completed']['acceptance_id']]
    assert ready['decision'] == 'ready_for_review'
    assert author['decision'] == result['decision'] == 'accepted'
    # A fresh read after handoff may observe the exact same Review later.
    # Keep every candidate field, including target version and revision token.
    def candidate(verdict):
        subject = verdict['subject']
        snapshot = dict(subject['snapshot'])
        assert snapshot.pop('observed_at')
        return {**subject, 'snapshot': snapshot}

    assert candidate(ready) == candidate(author)
    assert author['subject']['stage'] == 'author'
    assert author['subject']['version']['id'] == e['delivery']['commit']
    assert result['subject']['stage'] == 'merge_result'
    assert result['subject']['merge_request_id'] == merge['request_id']
    assert result['subject']['version'] == merge['receipt']['result']
    for a in (ready, author, result):
        assert a['delivery_id'] == delivery and a['verifier'] == ready['verifier']
        assert any(c['source'] == 'independent_execution' and c['result'] == 'passed'
                   and c['commit'] == a['subject']['version']['id'] for c in a['checks'])


def overlapping_workers(out, room, assignments, tasks):
    running = []
    for a in assignments:
        if a['task']['native_id'] not in {str(n) for n in tasks[:2]}:
            continue
        path = out / 'data/rooms' / room['room_id'] / 'agents' / a['worker']['membership_id'] / 'agent.json'
        if path.exists() and (json.loads(path.read_text()).get('turn') or {}).get('status') == 'running':
            running.append(a['id'])
    return running if len(set(running)) == 2 else []


def verify_alpha_rework(original_alpha, revised):
    assert original_alpha and revised['assignment'] == original_alpha['assignment'] and revised['baseline'] == original_alpha['baseline']
    assert revised['delivery']['review_snapshot']['review'] == original_alpha['delivery']['review_snapshot']['review']
    assert revised['delivery_id'] != original_alpha['delivery_id']
    assert any(a['delivery_id'] == original_alpha['delivery_id'] and a['decision'] == 'changes_requested'
               and any(c['source'] == 'independent_execution' and c['result'] == 'failed' for c in a['checks'])
               for a in revised['acceptances']), 'initial Alpha lacks a failed independent check and formal rework'


def run(g):
    q, out, api, native, report, save = (g[k] for k in ('q', 'out', 'api', 'native', 'report', 'save'))
    codex = q.get('codex_worker', False)
    multi = q.get('multi_device', False)
    if multi:
        from collaboration_w3e import DualJourney
        journey = DualJourney(out, q, report)
    receipts = {}
    if codex:
        report['codex_receipts'] = receipts
    mode = q['merge_mode']
    p3v = q.get('service_reviewed', False)
    started = time.monotonic()
    report.update(merge_mode=mode, recovery_mode=q.get('recovery_mode','crash'), scope='M4 extracted archive, real model/Hub, original browser actions')
    caller, epoch, source_auth = g['caller'], g['epoch'], g['source_identity']
    q['marker'] = out.name
    folder = 'm4code'
    native('--json', 'repo', 'create', q['repo'])
    # Main already exists. Require a real native approval on final integration
    # too, independently of the original human's TeamX target authorization.
    native('--json', 'repo', 'protect', q['repo'], 'main', '--check', 'scion/review', '--no-force')
    report['final_native_approval_required'] = True
    # Real native scion/review protection requires an independent account, even
    # when TeamX intentionally omits ordinary Lead technical acceptance.
    report['platform_accounts'] = {'author': q['subject'], 'reviewer': q['reviewer_subject']}
    assert q['subject'] != q['reviewer_subject'] and not q['reviewer_subject'].startswith('agent:')

    def create(name, kind, body, parent=None):
        args = ['--json', '--repo', q['repo'], 'issue', 'create', 'M4 ' + name, '--kind', kind, '--body', body, '--idempotency-key', out.name + '-' + name]
        if parent:
            args += ['--parent', parent]
        n = native(*args)['number']
        g['created'].append(n)
        save('created-tasks.json', g['created'])
        return n

    lead_requirements = ('Two independent leaves then final integration. Final result requires alpha.value()=="ALPHA_V2" and beta.value()=="BETA". '
                         'Follow the frozen merge mode. For automatic ordinary subtasks the backend alone handles handoff/merge/completion; no Lead technical acceptance or tests for those leaves. Do not independently test or check out leaf heads, leaf merge results, or the Epic baseline, even as combined baseline verification. Wait for the final integration worker formal delivery, then test only its exact author candidate and actual merge result. '
                         'For reviewed tasks independently check exact author versions in your own Workspace, including the external ALPHA_V2 requirement. '
                         'Alpha initial self-tests deliberately use ALPHA: record the actual failed independent requirement, formally request_changes with kind=rework on that original delivery/Review, and have the worker update its implementation AND test to ALPHA_V2. '
                         'After successful checks save ready_for_review, finish submit, save accepted author verdict, managed merge, independently test the EXACT actual merge result, save merge_result accepted and finish close_completed. '
                         'Native platform approval is done by a different human account; never approve or bypass it. Wait for the original platform facts and notification. '
                         'Final integration ALWAYS needs independent author and actual merge result checks. Final main authority is withheld until the original human uses the collaboration Room card. '
                         'After ready_for_review, finish submit and save the actual accepted AUTHOR conclusion, then attempt managed merge. Only on the actual missing final authorization gate, end your turn and await the automatic human_update; after that event continue the same final workflow WITHOUT another human prompt. '
                         'Use current status and original stable operation IDs. On unknown writes end and await the original operator reconcile. Never sleep/poll for a human or call wait_agent. No deployment.')
    if mode == 'auto':
        lead_requirements = lead_requirements.replace('Alpha initial self-tests deliberately use ALPHA: record the actual failed independent requirement, formally request_changes with kind=rework on that original delivery/Review, and have the worker update its implementation AND test to ALPHA_V2. ', '')
    if p3v:
        report['scope'] = 'P3v real model/Hub and original browser actions'
        lead_requirements = (
            'Two independent leaves then final integration. Final result requires alpha.value()=="ALPHA_V2" and beta.value()=="BETA". '
            'Follow the frozen policy and formal inputs. For reviewed work independently test the exact author candidate and actual merge result in your own Workspace. '
            'Use tools list and tools skill ENTRY --topic managed-code. Use tools run for Scion, never separate scn, environment or server diagnostics. '
            'Respect service-owned steps, platform approval by another human and the original human final authorization. Never poll or deploy. '
        )
        if mode == 'lead_review':
            lead_requirements += ('Before approving Alpha for merge, independently require ALPHA_V2 even when its initial ALPHA self-tests pass. This is a requirement for Alpha itself. Record the actual failure and formally request rework '
                                  'of implementation and test on the same Assignment and Review.')
    if q.get('gateway'):
        lead_requirements += (' Stay within this Epic and its three tasks. Only the Beta worker needs to ask the human a question. '
                              'As Lead, do not create unrelated questions or probe other issues.')
    if multi:
        lead_requirements = lead_requirements.replace('Two independent', 'Three independent').replace('three tasks', 'four tasks')
        lead_requirements += ' Also require gamma.value()=="GAMMA". While Beta waits for a human answer, advance the other independent tasks.'
    q['epic'] = create('epic', 'epic', lead_requirements)
    workspace = (' Work only in your prepared original Workspace and branch. Use tools list then tools skill ENTRY --topic managed-code; '
                 'never invoke scn directly in shell, switch branches or read peer/credential/server files. ')
    common = (workspace +
              'Checkpoint a plan without branch/commit. Run the stated tests, commit ONLY named files with --author "TeamX Acceptance <acceptance@teamx.local>". '
              'Use collaboration publish with expected_head=FULL_ACTUAL_COMMIT, review, then delivery using publication_id and review_request_id=EXACT_SAVED_REVIEW_OPERATION_ID, actual commit, changed_paths, verification_refs, unverified=[] and '
              'author_checks=[{commit:FULL_ACTUAL_COMMIT,description:ACTUAL_TEST_COMMAND,result:passed,required:true,evidence:[ACTUAL_OUTPUT_REFERENCE]}]. '
              'Read scoped --help; every mutation needs --id STABLE_ID as CLI flag. Save current status and mutation in the SAME shell call for a fresh revision. '
              'Never native claim/submit/close/merge. Stop after formal delivery. Rework keeps the original Assignment, baseline, Membership and Review; supersede with a new delivery ID and supersedes_delivery_id.')
    if p3v:
        common = (workspace + 'Checkpoint a plan, run the stated tests and commit only named files '
                  'with --author "TeamX Acceptance <acceptance@teamx.local>". Use managed-code guidance and submit_delivery. '
                  'Preserve the original Assignment and Review on formal rework.')
    if codex:
        common = ' Use the prepared workspace, run the specified check and submit only the named files via submit_delivery. Keep the original Review on formal rework.'
    q['tasks'] = []
    leaves = ['alpha', 'beta', 'gamma'] if multi else ['alpha', 'beta']
    for name in leaves + ['integration']:
        if name == 'integration':
            body = f'Your prepared baseline already contains both exact dependency merge results. Do NOT cherry-pick. Preserve {folder}/alpha.py and beta.py; add ONLY {folder}/test_integration.py using unittest to assert ALPHA_V2 and BETA. Run python3 -B -m unittest discover -s {folder} -v.'
        else:
            value = 'ALPHA_V2' if name == 'alpha' and mode == 'auto' else name.upper()
            body = f'Implement ONLY {folder}/{name}.py with value() returning "{value}" and {folder}/test_{name}.py using unittest to assert that exact value. Run python3 -B -m unittest discover -s {folder} -p test_{name}.py -v. If formally asked to rework alpha, change both implementation and test to ALPHA_V2, rerun and publish on the SAME Review.'
        if multi and name == 'integration':
            body = body.replace('both exact', 'all three exact').replace('and beta.py', ', beta.py and gamma.py').replace('and BETA.', ', BETA and GAMMA.')
        if codex and name == 'beta':
            body = body.replace('"BETA"', 'the exact string chosen by the human')
            body += ' Before implementation ask the human via collaboration question to select BETA or BETA_ALT. Wait for the answer. Do not infer a default from the Epic.'
        if codex:
            python = '/usr/bin/python3' if q.get('worker_os') == 'linux' else worker.PYTHON
            body = body.replace('python3 -B', python + ' -B')
        q['tasks'].append(create(name, 'task', body + common, q['epic']))
    for dep in q['tasks'][:-1]:
        native('--json', '--repo', q['repo'], 'issue', 'dep', 'add', q['tasks'][-1], '--blocked-by', dep)
    original = api('/v1/send', {**source_auth, 'client_message_id': 'm4-source-intent', 'text':
        f'Start isolated collaboration for Epic #{q["epic"]} in {q["repo"]}; final integration is #{q["tasks"][-1]}. '
        f'Use {mode} ordinary subtask merge mode. Create a unique Epic branch, publish and Review and merge leaves there. '
        'Keep final main merge UNAUTHORIZED until I use the original browser card. No deployment. The Lead should autonomously follow the original Epic requirements and original events; do not wait for per-task stage prompts. '
        'First show the normal startup card for my selection. '})
    selection = {'source_seq': original['seq'], 'name': q['marker'], 'task_url': q['origin'] + '/' + q['repo'] + '/issues/' + str(q['epic']), 'integration_id': str(q['tasks'][-1]), 'subtask_merge_mode': mode, 'confirm_start': True, 'max_parallel_workers': 1 if codex and not multi else 2}
    api('/v1/send', {**source_auth, 'client_message_id': 'm4-source-launch', 'text':
        'Run only "$TEAMX_CLI" collaboration launch --id m4-archive-launch --input - with the following JSON on stdin. Do not query launch-status first, inspect files or environment, or implement code. On error report it and stop. End after the original awaiting_confirmation card or dispatch_enabled receipt, no polling or additional startup.\n' + json.dumps(selection)})
    source_agent = api('/v1/member/list', source_auth)['members'][0]
    api('/v1/member/run', {**source_auth, 'agent_id': source_agent['agent_id'], 'membership_id': source_agent['membership_id']})
    save('scenario.json', q)

    def browser(phase, operation=None):
        if operation is not None:
            save(phase + '-operation.json', operation)
        p = subprocess.run(['node', 'testdata/collaboration_merge_m4_browser.cjs', str(out / 'scenario.json'), q.get('gateway') or g['base'], phase], capture_output=True, timeout=240)
        (out / (phase + '-browser.log')).write_bytes(p.stdout + p.stderr)
        assert p.returncode == 0, 'M4 browser failed: ' + phase

    browser('startup')
    deadline = time.monotonic() + 180
    while True:
        matches = [r for r in api('/v1/rooms')['rooms'] if r['name'] == q['marker']]
        if matches and matches[0].get('service'):
            break
        assert time.monotonic() < deadline, 'original startup did not finish'
        time.sleep(.5)
    room = matches[0]
    identity = {k: room[k] for k in ('room_id', 'room_instance')}
    report['room'] = identity
    save('created-room.json', room)
    auth = {'service_epoch': epoch, 'caller': caller, **identity}
    view = lambda: api('/v1/collaboration/view', auth)
    deadline = time.monotonic() + 120
    while not view()['control'].get('dispatch_enabled'):
        assert time.monotonic() < deadline, 'original launch did not admit dispatch'
        time.sleep(.5)
    if p3v:
        scope = view()['scope']
        assert scope['version'] == 4 and scope['code_policy']['subtask_merge_mode'] == mode, 'wrong public workflow'
    # Protect the existing Epic after its authorized creation; a check on a
    # not-yet-existing branch would incorrectly gate the fixture bootstrap.
    native('--json', 'repo', 'protect', q['repo'], 'epics/*', '--check', 'scion/review', '--no-force')
    def restart(label):
        view_before_restart = view()
        save(label + '-pre-shutdown-view.json', view_before_restart)
        if q.get('recovery_mode') == 'normal':
            g['process'].send_signal(signal.SIGTERM)
            assert g['process'].wait(60) == 0, 'completed owner normal shutdown failed'
            report[label + '_shutdown_exit_code'] = 0
        else:
            # Model an actual process crash. Orderly shutdown intentionally stops
            # and releases live work, so SIGTERM is not a restart of live owners.
            parent = g['process'].pid
            tree = {}
            for row in subprocess.check_output(['ps', '-axo', 'pid=,ppid=']).splitlines():
                pid, ppid = map(int, row.split())
                tree.setdefault(ppid, []).append(pid)
            descendants, pending = [], [parent]
            while pending:
                children = tree.get(pending.pop(), [])
                descendants.extend(children)
                pending.extend(children)
            def identity(pid):
                return subprocess.run(['ps', '-p', str(pid), '-o', 'lstart=,comm='], capture_output=True).stdout.strip()
            identities = {pid: identity(pid) for pid in descendants}
            g['process'].kill()
            assert g['process'].wait(30) == -signal.SIGKILL
            for pid in reversed(descendants):
                if identities[pid] and identity(pid) == identities[pid]:
                    try: os.kill(pid, signal.SIGTERM)
                    except ProcessLookupError: pass
            limit = time.monotonic() + 10
            alive = descendants
            while alive and time.monotonic() < limit:
                alive = [pid for pid in alive if identities[pid] and identity(pid) == identities[pid] and subprocess.run(['ps', '-p', str(pid), '-o', 'state='], capture_output=True).stdout.strip() != b'Z']
                if alive: time.sleep(.1)
            for pid in alive:
                if identity(pid) == identities[pid]:
                    try: os.kill(pid, signal.SIGKILL)
                    except ProcessLookupError: pass
            save(label + '-crash-processes.json', {'server_pid': parent, 'descendant_pids': descendants, 'terminated_remaining_pids': alive, 'server_exit_code': -signal.SIGKILL})
            report[label + '_shutdown_exit_code'] = -signal.SIGKILL
        server_env = g['server_env']
        process = subprocess.Popen([str(g['release'] / 'bin/teamx'), 'serve', '--config', q['config'], '--merge-window', '0s'], cwd=out, env=server_env, stdout=subprocess.PIPE, stderr=(out / (label + '-restart.log')).open('wb'))
        g['process'] = process
        with g['selectors'].DefaultSelector() as selector:
            selector.register(process.stdout, g['selectors'].EVENT_READ)
            assert selector.select(45)
            ready = json.loads(process.stdout.readline())
        g['base'], g['ready'] = ready['endpoint'], ready
        auth['service_epoch'] = ready['service_epoch']
        restored = view()
        save(label + '-restart-view.json', restored)
        return restored

    if q.get('recovery_mode') == 'worker-crash':
        from collaboration_remote_worker import crash_during_turn
        crash_during_turn(out, g['worker_process'], restart, report)
        return

    approved = set()
    inspected = set()
    merge_recovered = False
    original_alpha = None
    final_authorized = False
    deadline = time.monotonic() + 1500
    while True:
        v = view()
        save('latest-view.json', v)
        if codex:
            worker.observe(out, v, receipts, 2 if multi else 1)
        executions = v.get('executions', [])
        if codex:
            can_answer = not multi or journey.observe(v)
            if can_answer and v['progress']['pending_answers'] and not report.get('human_decision'):
                question, = v['questions']
                beta = next((e for e in executions if e['assignment']['task']['native_id'] == str(q['tasks'][1])), None)
                assert beta is not None, 'unexpected question before Beta was assigned'
                assert question['assignment_id'] == beta['assignment']['id']
                assert question['question_owner'] == beta['assignment']['worker']
                assert 'BETA' in question['question']['text']
                # Answering from the detail page can itself publish the question.
                # Require the Lead's original public notice before that action.
                assert question['question'].get('room_seq', 0) > 0, 'worker question was not published'
                save('question.json', question)
                browser('pause')
                assert view()['control']['paused']
                browser('answer')
                answered = view()
                save('answered.json', answered)
                assert answered['control']['paused']
                item, = answered['questions']
                assert item['question']['question_ref'] == question['question']['question_ref']
                answer, = item['question']['answers']
                assert answer['message']['text'] == 'BETA' and answer['message']['author'] == caller
                browser('continue')
                continued = view()
                save('continued.json', continued)
                assert not continued['control']['paused'] and not continued['control'].get('pending')
                resumed = next(e for e in continued['executions'] if e['assignment']['id'] == question['assignment_id'])
                assert not resumed['paused'] and resumed['handoff_seq'] == beta['handoff_seq']
                report['human_decision'] = 'BETA'
                continue
        elif p3v and not report.get('overlapping_original_turns'):
            running = overlapping_workers(out, identity, v['assignments'], q['tasks'])
            if running:
                report['overlapping_original_turns'] = running
                save('overlap.json', running)
        alpha = next((e for e in executions if e['assignment']['task']['native_id'] == str(q['tasks'][0])), None)
        if alpha and alpha.get('delivery') and original_alpha is None:
            original_alpha = alpha
            save('original-alpha.json', alpha)
        for op in v.get('operations', []):
            if (p3v and op['kind'] == 'operator_reconcile' and op['status'] == 'pending'
                    and op.get('write_available') and op.get('notice_seq') and op['operation_id'] not in inspected):
                prior = next(e for e in executions if e['assignment']['id'] == op['assignment_id'])
                recovery = {
                    'code_publication_requires_reconciliation': ('publications', 'published'),
                    'code_review_requires_reconciliation': ('code_reviews', 'saved'),
                }.get(prior.get('error'))
                if recovery:
                    records, confirmed = recovery
                    original = prior[records][-1]
                    assert original['state'] == 'unknown'
                    inspected.add(op['operation_id'])
                    save(records + '-before-' + original['request_id'] + '.json', prior)
                    browser('reconcile', op)
                    restored = view()
                    after = next(e for e in restored['executions'] if e['assignment']['id'] == op['assignment_id'])
                    assert [p['request_id'] for p in prior[records]] == [p['request_id'] for p in after[records]]
                    assert after[records][-1]['state'] == confirmed, 'original operation not confirmed'
                    report.setdefault(records + '_inspections', []).append(original['request_id'])
                    if after.get('paused'):
                        save('resume-view.json', {'executions': [after]})
                        browser('resume')
                    break
            if mode == 'auto' and q.get('recovery_mode') != 'normal' and op['kind'] == 'operator_reconcile' and op['status'] == 'pending' and op.get('write_available') and op.get('notice_seq') and not merge_recovered:
                prior = next(e for e in executions if e['assignment']['id'] == op['assignment_id'])
                save('merge-loss-before.json', prior)
                restored = restart('merge-loss')
                after = next(e for e in restored['executions'] if e['assignment']['id'] == prior['assignment']['id'])
                assert [m['request_id'] for m in after.get('code_merges', [])] == [m['request_id'] for m in prior.get('code_merges', [])]
                save('resume-view.json', restored)
                if any(o['kind'] == 'operator_reconcile' and o['status'] == 'pending' and o.get('write_available') for o in restored.get('operations', [])):
                    browser('reconcile', op)
                browser('resume')
                merge_recovered = True
                report['merge_lost_response_restart_original_request'] = True
                break
            if op['kind'] == 'native_approval' and op['status'] == 'pending' and op.get('notice_seq'):
                e = next(e for e in executions if e['assignment']['id'] == op['assignment_id'])
                if mode == 'lead_review' and e['assignment']['task']['native_id'] == str(q['tasks'][0]):
                    verify_alpha_rework(original_alpha, e)
                snapshot = e['delivery']['review_snapshot']
                number = snapshot['review']['native_id']
                key = (number, snapshot['token'])
                if key in approved:
                    continue
                save('approval-before-' + number + '.json', op)
                if not p3v:
                    browser('approval', op)
                # A true different native human credential, no TeamX acceptance
                # or approval mutation by an Agent sharing the author account.
                env = dict(g['native_env'], SCION_CREDENTIALS_FILE=q['reviewer_credentials'])
                args = [str(g['release'] / 'bin/scn'), '--json', '--repo', q['repo'], 'review', 'approve', str(number)]
                result = subprocess.run(args, env=env, capture_output=True, timeout=45)
                (out / ('approval-' + number + '.log')).write_bytes(result.stdout + result.stderr)
                assert result.returncode == 0, 'independent platform approval failed'
                approved.add(key)
                report['independent_platform_approvals'] = [list(k) for k in sorted(approved)]
            if op['kind'] == 'final_authorization' and op['status'] == 'pending' and op.get('write_available') and op.get('notice_seq') and not final_authorized:
                assert len([e for e in executions if e['phase'] == 'completed' and e['local_settled']]) == len(leaves)
                save('authorization-before.json', op)
                browser('authorize-loss', op)
                before = view()
                save('authorization-after-lost-response.json', before)
                if p3v and q['recovery_mode'] == 'normal':
                    # Preserve the running Lead session. Check the original grant
                    # at the completed service restart below.
                    original_grant = next(e['final_authorization'] for e in before['executions'] if e['assignment']['id'] == op['assignment_id'])
                    report['browser_final_authorization'] = final_authorized = True
                    break
                restored = restart('authorization-loss')
                granted = next(e for e in restored['executions'] if e['assignment']['id'] == op['assignment_id'])
                original_grant = next(e for e in before['executions'] if e['assignment']['id'] == op['assignment_id'])
                assert granted['final_authorization'] == original_grant['final_authorization']
                browser('authorized', op)
                save('resume-view.json', restored)
                browser('resume')
                report['authorization_lost_response_restart_original_grant'] = True
                final_authorized = True
                report['browser_final_authorization'] = True
        if len(executions) == len(q['tasks']) and all(e['phase'] == 'completed' and e['local_settled'] for e in executions):
            if not codex or worker.archived(v['assignments'], len(q['tasks'])):
                break
        assert time.monotonic() < deadline, 'M4 original workflow did not settle; inspect latest-view and original sessions'
        time.sleep(1)
    results = [next(e for e in executions if e['assignment']['task']['native_id'] == str(n)) for n in q['tasks']]
    report['results'] = results
    assert final_authorized and approved
    if mode == 'auto' and q.get('recovery_mode') != 'normal':
        assert merge_recovered, 'automatic merge response-loss recovery was not exercised'
    for e in results:
        assert e['code_completion']['source_completed'] and e['code_merges'][-1]['receipt']['state'] == 'merged'
    if mode == 'auto':
        for e in results[:-1]:
            assert not e.get('acceptances'), 'automatic ordinary subtask fabricated technical acceptance'
            assert e['code_merges'][-1]['basis']['kind'] == 'automatic'
    else:
        revised = results[0]
        verify_alpha_rework(original_alpha, revised)
        report['failed_check_formal_same_review_rework'] = True
    assert results[-1].get('acceptances'), 'final integration lacks independent technical conclusions'
    if p3v:
        if codex:
            assert report.get('human_decision') == 'BETA'
        else:
            assert report.get('overlapping_original_turns'), 'no overlapping original worker turns observed'
        for i, e in enumerate(results):
            attempts = e['delivery_submissions']
            assert all(s['state'] in ('not_applied', 'delivered') for s in attempts)
            submissions = [s for s in attempts if s['state'] == 'delivered']
            assert len(submissions) == (2 if i == 0 and mode == 'lead_review' else 1)
            assert submissions[-1]['id'] == e['delivery_id'] and submissions[-1]['state'] == 'delivered'
            if len(submissions) == 2:
                # Managed commits can derive the predecessor from the formal
                # request. Verify the saved relationship even when omitted by the author.
                first, revised = e['delivery_versions']
                assert first['id'] == submissions[0]['id'] == original_alpha['delivery_id']
                assert revised['id'] == submissions[1]['id'] and revised['supersedes_delivery_id'] == first['id']
                assert first['delivery']['commit'] != revised['delivery']['commit']
                if not e.get('managed_commit') or submissions[1]['input'].get('supersedes_delivery_id'):
                    assert submissions[1]['input']['supersedes_delivery_id'] == first['id']
                assert submissions[0]['author'] == submissions[1]['author']
            if i == len(leaves) or mode == 'lead_review':
                check_service_reviewed(e)
    check_integration_inputs(results[-1], results[:-1], len(leaves))
    final = results[-1]['code_merges'][-1]['receipt']['result']['id']
    checkout = out / 'independent-final'
    native('clone', q['origin'] + '/' + q['repo'], checkout, '--ref', 'main')
    assert json.loads((checkout / '.scion/state.json').read_text())['base'] == final
    result = subprocess.run(['python3', '-B', '-m', 'unittest', 'discover', '-s', folder, '-v'], cwd=checkout, capture_output=True, timeout=30)
    (out / 'independent-final.log').write_bytes(result.stdout + result.stderr)
    count = re.search(rb'Ran (\d+) tests?', result.stderr)
    assert result.returncode == 0 and count and int(count.group(1)) >= len(q['tasks'])
    report['independent_test_count'] = int(count.group(1))
    report['independent_final_version'] = final
    report['elapsed_seconds'] = round(time.monotonic() - started, 3)
    g['browser']('code-delivery')
    # The same immutable archive and data survive an actual process restart.
    g['process'].send_signal(signal.SIGTERM)
    assert g['process'].wait(60) == 0
    server_env = g['server_env']
    process = subprocess.Popen([str(g['release'] / 'bin/teamx'), 'serve', '--config', q['config'], '--merge-window', '0s'], cwd=out, env=server_env, stdout=subprocess.PIPE, stderr=(out / 'restart.log').open('wb'))
    g['process'] = process
    with g['selectors'].DefaultSelector() as selector:
        selector.register(process.stdout, g['selectors'].EVENT_READ)
        assert selector.select(45)
        ready = json.loads(process.stdout.readline())
    g['base'], g['ready'] = ready['endpoint'], ready
    restored = api('/v1/collaboration/view', {'service_epoch': ready['service_epoch'], 'caller': caller, **identity})
    assert len(restored['executions']) == len(q['tasks']) and all(e['phase'] == 'completed' and e['local_settled'] for e in restored['executions'])
    assert {e['delivery_id'] for e in restored['executions']} == {e['delivery_id'] for e in results}
    assert {e['code_merges'][-1]['request_id'] for e in restored['executions']} == {e['code_merges'][-1]['request_id'] for e in results}
    if p3v and q['recovery_mode'] == 'normal':
        final_execution = next(e for e in restored['executions'] if e['assignment']['id'] == results[-1]['assignment']['id'])
        assert final_execution['final_authorization'] == original_grant
        report['authorization_lost_response_restart_original_grant'] = True
    if codex:
        assert restored['codex_model'] == v['codex_model']
        if q.get('remote_worker'):
            assert v['remote'] and restored['remote'] and restored['codex_host'] == v['codex_host']
            grant = json.loads((out/'data/worker-grant.json').read_text())
            members = json.loads((out/'data/rooms'/restored['room_id']/'collaboration/members.json').read_text())
            assert len(members['assignments']) == len(q['tasks'])
            if multi:
                journey.finish(members)
            else:
                assert all(a['device'] == grant['Device'] for a in members['assignments'])
            report['restart_retained_remote_device'] = True
        worker.check_workers(restored, receipts, len(q['tasks']))
        assert restored['questions'] == v['questions'] and not restored['progress']['pending_answers']
    report['restart_retained_completed_receipts'] = True
    save('restart-view.json', restored)
    if p3v and mode == 'auto' and q['recovery_mode'] == 'normal':
        # The only human decisions in this scenario have dedicated actions.
        for stage, snapshot in [('completed', v), ('restarted', restored)]:
            assert snapshot['progress']['pending_answers'] == 0 and not snapshot.get('questions'), (
                f'{stage}: PR approval or final authorization created a separate business question')
    interventions = sorted(p.name for p in out.glob('diagnostic*intervention.json'))
    report['manual_interventions'] = interventions
    report['autonomous_journey_passed'] = not interventions
    save('report.json', report)
    assert not interventions, 'manual diagnostic intervention prevents M4 autonomous journey acceptance'
