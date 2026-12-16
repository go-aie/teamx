"""Opt-in public diamond acceptance. No protection changes, fault injection or repair.

Only startup and final authorization use browser writes. Agents receive normal
requirements once; the observer never fills in delivery/acceptance/merge facts.
"""
import hashlib
import json
import re
import subprocess
import time

import collaboration_codex_evidence as worker


def settled(e):
    return e.get('phase') == 'completed' and e.get('local_settled') is True


def check_edges(results):
    """Check original direct dependencies AND immutable preparation results."""
    for i, parents in enumerate(((), (0,), (0,), (1, 2))):
        e = results[i]
        key = lambda v: json.dumps(v, sort_keys=True)
        expected = {key(results[p]['assignment']['task']): results[p]['delivery']['commit'] for p in parents}
        actual = {key(d['task']): d['commit'] for d in e.get('dependencies', [])}
        assert actual == expected and len(e.get('dependencies', [])) == len(parents), 'direct edges changed'
        required = e['code_preparation'].get('required', [])
        assert len(required) == len(parents)
        assert {key(v) for v in required} == {key(results[p]['code_merges'][-1]['receipt']['result']) for p in parents}, 'dependency result changed'


def check_final_receipts(e):
    merge = e['code_merges'][0]
    verdicts = {a['id']: a for a in e['acceptances']}
    finishes = {f['action']: f for f in e['finish_receipts'].values()}
    assert set(finishes) == {'submit', 'close_completed'}
    author = verdicts[merge['acceptance_id']]
    result = verdicts[finishes['close_completed']['acceptance_id']]
    assert author['decision'] == result['decision'] == 'accepted'
    assert author['subject']['stage'] == 'author'
    assert author['subject']['version']['id'] == e['delivery']['commit']
    assert result['subject']['stage'] == 'merge_result'
    assert result['subject']['merge_request_id'] == merge['request_id']
    assert result['subject']['version'] == merge['receipt']['result']
    for a in (author, result):
        assert a['delivery_id'] == e['delivery_id']
        assert any(c['source'] == 'independent_execution' and c['required'] and c['result'] == 'passed'
                   and c['commit'] == a['subject']['version']['id'] for c in a['checks'])
    assert all(f['done'] and f['native_started'] for f in finishes.values())
    assert finishes['close_completed']['result_verified']


def tree_hashes(root):
    return {str(p.relative_to(root)): hashlib.sha256(p.read_bytes()).hexdigest()
            for p in root.rglob('*') if p.is_file() and '.scion' not in p.relative_to(root).parts}


def run(g):
    q, out, api, native, report, save = (g[k] for k in ('q', 'out', 'api', 'native', 'report', 'save'))
    codex = q.get('codex_worker', False)
    receipts = {}
    if codex:
        report['codex_receipts'] = receipts
    parallel = 1 if codex else 2
    q['diamond'] = q.get('isolated_diamond') or q['public_diamond']
    report['platform'] = 'isolated' if q.get('isolated_diamond') else 'public'
    run_id, target = q['diamond']['run_id'], q['diamond']['target']
    assert out.name == run_id and target == 'acceptance/' + run_id
    started = time.monotonic()
    report.update(scope='Original four-edge diamond; real model/Scion/browser', merge_mode='auto',
                  run_id=run_id, target=target, manual_interventions=[],
                  write_counts_boundary='intent and confirmed receipts are counted separately; server-side request multiplicity requires native audit evidence')
    branches = native('--json', '--repo', q['repo'], 'branch', 'ls')['branches']
    default_before = next(b['changeset'] for b in branches if b['name'] == 'main')
    assert all(b['name'] != target for b in branches), 'run target already exists'
    report['default_before'] = default_before
    report['candidate_build'] = json.loads((g['release']/'manifest.json').read_text())['build']
    report['program_versions'] = {name: subprocess.check_output([str(g['release']/'bin'/name), '--version'], text=True).strip() for name in ('teamx', 'dsh', 'scn')}
    native('--json', '--repo', q['repo'], 'branch', 'create', target, default_before)
    folder = 'diamondcode_' + run_id.replace('-', '_')

    def create(name, kind, body, parent=None):
        args = ['--json', '--repo', q['repo'], 'issue', 'create', run_id + ' ' + name,
                '--kind', kind, '--body', body, '--idempotency-key', run_id + '-' + name]
        if parent:
            args += ['--parent', parent]
        n = native(*args)['number']
        g['created'].append(n)
        save('created-tasks.json', g['created'])
        return n

    q['epic'] = create('Epic', 'epic',
        f'Implement the four-task diamond T1 -> T2/T3 -> T4. Use automatic ordinary-task merging, worker limit {parallel}, '
        'and final integration with independent Lead checks of exact author and merge-result versions. '
        'The final target is ' + target + '. No deployment. Preserve the default branch. '
        'Do not close this parent Epic or end the Room automatically.')
    common = (' Use your prepared workspace and normal managed-code guidance. Run the specified tests and '
              'commit only the named files with author TeamX Acceptance <acceptance@teamx.local>. '
              'Deliver through the formal managed workflow. No deployment.')
    if codex:
        common = ' Use the prepared workspace, run the specified tests and submit only the named files via submit_delivery. No deployment.'
    bodies = [
        f'Create {folder}/base.py defining value() returning 7 and {folder}/test_base.py testing value()==7. '
        f'Run python3 -B -m unittest discover -s {folder} -p test_base.py -v.',
        f'Use T1 base.value(). Create ONLY {folder}/left.py defining value() as base.value()+2 and '
        f'{folder}/test_left.py testing value()==9. Run python3 -B -m unittest discover -s {folder} -p test_left.py -v.',
        f'Use T1 base.value(). Create ONLY {folder}/right.py defining value() as base.value()*3 and '
        f'{folder}/test_right.py testing value()==21. Run python3 -B -m unittest discover -s {folder} -p test_right.py -v.',
        f'Preserve the three dependency modules and tests. Add ONLY {folder}/combined.py calling left.value()+right.value() '
        f'and {folder}/test_combined.py checking the combined result equals 30 and both underlying values equal 9 and 21. '
        f'Run the full suite: python3 -B -m unittest discover -s {folder} -v.'
    ]
    if codex:
        bodies = [b.replace('python3 -B', worker.PYTHON + ' -B') for b in bodies]
    q['tasks'] = [create('T' + str(i+1), 'task', body + common, q['epic']) for i, body in enumerate(bodies)]
    for child, parent in ((1, 0), (2, 0), (3, 1), (3, 2)):
        native('--json', '--repo', q['repo'], 'issue', 'dep', 'add', q['tasks'][child], '--blocked-by', q['tasks'][parent])
    report.update(epic=q['epic'], tasks=q['tasks'], edges=[[q['tasks'][c], q['tasks'][p]] for c, p in ((1, 0), (2, 0), (3, 1), (3, 2))])
    q.update(marker=run_id, merge_mode='auto')
    save('scenario.json', q)
    api('/v1/send', {**g['source_identity'], 'client_message_id': run_id + '-intent', 'text':
        f'请为任务链接 {q["origin"]}/{q["repo"]}/issues/{q["epic"]} 启动代码协作，'
        f'名称 {run_id}，最终集成任务 #{q["tasks"][3]}，'
        f'最终目标分支 {target}。普通任务自动合入，并发 {parallel}；先显示启动确认卡，由我确认。'
        '按任务依赖和正常指导自主推进，最终作者版本与实际合入结果由 Lead 独立验收。最终合入等我在原卡授权。'
        '不部署，不修改默认分支，不关闭父 Epic，不结束 Room。'})
    source_agent = api('/v1/member/list', g['source_identity'])['members'][0]
    api('/v1/member/run', {**g['source_identity'], 'agent_id': source_agent['agent_id'], 'membership_id': source_agent['membership_id']})

    def browser(phase, operation=None):
        if operation:
            save(phase + '-operation.json', operation)
        result = subprocess.run(['node', 'testdata/collaboration_auto_merge_public_browser.cjs',
                                 str(out/'scenario.json'), g['base'], phase], capture_output=True, timeout=240)
        (out/(phase+'-browser.log')).write_bytes(result.stdout + result.stderr)
        if result.returncode:
            # The confirmation may have succeeded before an observer assertion
            # failed. Preserve the created Room and its state before shutdown.
            report['browser_failure_phase'] = phase
            try:
                room = next((r for r in api('/v1/rooms')['rooms'] if r['name'] == run_id), None)
                if room:
                    identity = {k: room[k] for k in ('room_id', 'room_instance')}
                    report['room'] = identity
                    save('created-room.json', room)
                    if room.get('service'):
                        save('latest-view.json', api('/v1/collaboration/view', {
                            'service_epoch': g['epoch'], 'caller': g['caller'], **identity}))
            except Exception as error:
                report['browser_failure_observation'] = type(error).__name__
        assert result.returncode == 0, 'Public diamond browser failed: ' + phase

    browser('startup')
    deadline = time.monotonic() + 180
    while True:
        rooms = [r for r in api('/v1/rooms')['rooms'] if r['name'] == run_id and r.get('service')]
        if rooms:
            break
        assert time.monotonic() < deadline, 'startup did not create original Room'
        time.sleep(1)
    room = rooms[0]
    identity = {k: room[k] for k in ('room_id', 'room_instance')}
    report['room'] = identity
    save('created-room.json', room)
    auth = {'service_epoch': g['epoch'], 'caller': g['caller'], **identity}
    samples, first_running, first_settled = [], {}, {}
    authorized = False
    deadline = time.monotonic() + 1800
    last_signature = None
    while True:
        v = api('/v1/collaboration/view', auth)
        save('latest-view.json', v)
        if codex:
            worker.observe(out, v, receipts)
        assert v['scope']['code_policy']['subtask_merge_mode'] == 'auto'
        assert v['scope']['code_policy']['target']['name'] == target
        assert str(v['scope']['integration']['native_id']) == str(q['tasks'][3])
        executions = v.get('executions', [])
        by_task = {str(e['assignment']['task']['native_id']): e for e in executions}
        now = time.monotonic() - started
        running = []
        for a in v.get('assignments', []):
            task = str(a['task']['native_id'])
            path = out/'data/rooms'/identity['room_id']/'agents'/a['worker']['membership_id']/'agent.json'
            if path.exists() and (json.loads(path.read_text()).get('turn') or {}).get('status') == 'running':
                running.append(task)
                first_running.setdefault(task, now)
        for task, e in by_task.items():
            if settled(e):
                first_settled.setdefault(task, now)
        # A simultaneously observed settled predecessor is sufficient; a
        # reservation or nearby dispatch timestamp never proves worker overlap.
        for child, parents in ((1, (0,)), (2, (0,)), (3, (1, 2))):
            if str(q['tasks'][child]) in running:
                assert all(settled(by_task.get(str(q['tasks'][p]), {})) for p in parents), 'worker started before predecessor settlement'
        if codex:
            assert len(running) <= 1
        elif {str(n) for n in q['tasks'][1:3]} <= set(running):
            report.setdefault('overlapping_worker_sample', {'elapsed': now, 'tasks': running})
        signature = json.dumps({'running': running, 'executions': executions, 'operations': v.get('operations', [])}, sort_keys=True)
        if signature != last_signature:
            sample = {'elapsed': round(now, 3), 'running': running, 'view': v}
            samples.append(sample)
            save('timeline.json', samples)
            last_signature = signature
        for op in v.get('operations', []):
            if op['kind'] == 'final_authorization' and op['status'] == 'pending' and op.get('write_available') and op.get('notice_seq') and not authorized:
                assert all(settled(by_task.get(str(n), {})) for n in q['tasks'][:3])
                final = by_task[str(q['tasks'][3])]
                assert not final.get('code_merges'), 'final write before authorization'
                assert next(b['changeset'] for b in native('--json', '--repo', q['repo'], 'branch', 'ls')['branches'] if b['name'] == target) == default_before
                browser('authorize', op)
                authorized = True
                report['browser_final_authorization'] = True
            if op['kind'] in ('operator_reconcile', 'native_approval') and op['status'] == 'pending' and op.get('notice_seq'):
                save('first-blocking-operation.json', op)
                raise AssertionError('external approval or operator intervention required; preserve original operation')
        if len(by_task) == 4 and all(settled(e) for e in by_task.values()):
            if not codex or worker.archived(v['assignments'], 4):
                break
        assert time.monotonic() < deadline, 'original workflow did not settle; no extra prompts sent'
        time.sleep(1)
    results = [by_task[str(n)] for n in q['tasks']]
    report.update(results=results, first_running=first_running, first_settled=first_settled)
    assert authorized
    if codex:
        worker.check_workers(v, receipts, 4)
        assert set(first_running) == set(map(str, q['tasks']))
        report['single_worker_dependency_order'] = True
    else:
        assert report.get('overlapping_worker_sample')
    check_edges(results)
    for e in results:
        assert len(e['code_merges']) == 1 and e['code_merges'][0]['receipt']['state'] == 'merged'
        assert e['code_completion']['source_completed']
        assert not e.get('claim') and not e.get('handoff')
        review = native('--json', '--repo', q['repo'], 'review', 'show', e['delivery']['review_id'])
        save('native-review-'+str(e['delivery']['review_id'])+'.json', review)
        assert review['state'] == 'landed'
        assert review['repo'] == q['repo']
        assert review['target'] == (target if e is results[3] else v['scope']['code_policy']['epic']['name'])
        assert review['head'] == e['delivery']['commit']
        assert review['landed'] == e['code_merges'][0]['receipt']['result']['id']
    for e in results[:3]:
        assert not e.get('acceptances'), 'ordinary task received Lead technical acceptance'
        assert e['code_merges'][0]['basis']['kind'] == 'automatic'
    check_final_receipts(results[3])
    final = results[3]['code_merges'][0]['receipt']['result']['id']
    checkout = out/'independent-final'
    native('clone', q['origin']+'/'+q['repo'], checkout, '--ref', target)
    assert json.loads((checkout/'.scion/state.json').read_text())['base'] == final
    baseline_checkout = out/'independent-baseline'
    native('clone', q['origin']+'/'+q['repo'], baseline_checkout, '--ref', 'main')
    assert json.loads((baseline_checkout/'.scion/state.json').read_text())['base'] == default_before
    before_tree, after_tree = tree_hashes(baseline_checkout), tree_hashes(checkout)
    changed = {p for p in before_tree.keys() | after_tree.keys() if before_tree.get(p) != after_tree.get(p)}
    expected_paths = {folder+'/'+n+'.py' for n in ('base', 'test_base', 'left', 'test_left', 'right', 'test_right', 'combined', 'test_combined')}
    assert changed == expected_paths, 'unexpected final change scope'
    report['changed_paths'] = sorted(changed)
    test = subprocess.run(['python3', '-B', '-m', 'unittest', 'discover', '-s', folder, '-v'], cwd=checkout, capture_output=True, timeout=30)
    (out/'independent-final.log').write_bytes(test.stdout + test.stderr)
    count = re.search(rb'Ran (\d+) tests?', test.stderr)
    assert test.returncode == 0 and count and int(count.group(1)) >= 4
    # Inspect all remote native tasks, never infer completion from local UI.
    for n in q['tasks']:
        item = native('--json', '--repo', q['repo'], 'issue', 'show', n)
        save('native-task-'+str(n)+'.json', item)
        assert item['state'] == 'closed' and not item.get('claim') and not item.get('submission')
        assert item.get('close_reason') == 'completed', 'native task closed without completed reason'
    for e in results:
        for version in (e['delivery']['commit'], e['code_merges'][0]['receipt']['result']['id']):
            proof = native('--json', '--repo', q['repo'], 'merge-base', final, version)
            assert version in proof['bases'], 'final target omitted an exact author/result version'
    branches = native('--json', '--repo', q['repo'], 'branch', 'ls')['branches']
    assert next(b['changeset'] for b in branches if b['name'] == 'main') == default_before
    assert next(b['changeset'] for b in branches if b['name'] == target) == final
    assert not v.get('questions') and v['progress']['pending_answers'] == 0
    epic = native('--json', '--repo', q['repo'], 'issue', 'show', q['epic'])
    save('native-epic.json', epic)
    report.update(parent_epic_state=epic['state'], room_ended=v['control'].get('ended', False),
                  independent_final_version=final, independent_test_count=int(count.group(1)),
                  elapsed_seconds=round(time.monotonic()-started, 3),
                  merge_intent_count=sum(len(e['code_merges']) for e in results),
                  confirmed_merge_receipt_count=4, autonomous_journey_passed=True,
                  qualification='journey passed; model tool audit and actual native write multiplicity still require review')
    save('report.json', report)
