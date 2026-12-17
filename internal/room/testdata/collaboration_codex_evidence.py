"""Join Codex's native receipt with the Room's settled read, without exporting text."""
import hashlib
import json

PYTHON = '/Library/Developer/CommandLineTools/Library/Frameworks/Python3.framework/Versions/Current/bin/python3'


def observe(out, view, receipts, parallel=1):
    assert view['codex_model'] == 'gpt-6.1-sol' and view['max_parallel_workers'] == parallel
    for a in view.get('assignments', []):
        worker = a['worker']
        root = out/'data/rooms'/view['room_id']/'agents'/worker['membership_id']
        sessions = root
        if view.get('remote'):
            sessions = out.parent/(out.name+'-worker')/hashlib.sha256(a['id'].encode()).hexdigest()/'sessions'
        for file in sessions.glob('session.json.dsh*/codex.json'):
            state = json.loads(file.read_text())
            binding = state['Binding']
            assert state['Assignment'] == a['id'] and state['Model'] == view['codex_model']
            assert binding['room_id'] == view['room_id'] and binding['room_instance'] == view['room_instance']
            assert all(binding[k] == worker[k] for k in ('membership_id', 'agent_id', 'room_id', 'room_instance'))
            call = state['Call']
            if not call:
                continue
            if call in receipts:
                previous = receipts[call]
                assert (previous['assignment'], previous['thread'], previous['native_turn'], previous['body_sha256']) == (
                    a['id'], state['Thread'], state['Turn'], state['BodySHA256'])
                continue
            # Platform access belongs to the host. The native checkout must
            # not carry the platform CLI's environment or operating guide.
            journal = json.loads((root.parent.parent/'collaboration/members.json').read_text())
            saved, = [x for x in journal['assignments'] if x['id'] == a['id']]
            access = saved['workspace_preparation']
            assert not access['ToolEnv'] and not access['Instructions']
            owner = json.loads((root/'input-state.json').read_text())
            if call not in owner.get('calls', {}):
                continue
            request = owner['calls'][call]['request']
            attempt, = [x for x in owner['attempts'] if x['request'] == request]
            if attempt['phase'] != 'settled':
                continue
            assert attempt['received'] and attempt['kind'] == 'room'
            assert attempt['execution']['generation'] == binding['Generation']
            assert owner['owner']['MembershipID'] == worker['membership_id']
            raw = (root/'input-results'/(attempt['page_id']+'.json')).read_bytes()
            assert raw.startswith(b'{"body":') and raw.rstrip().endswith(b'}')
            body = raw.rstrip()[len(b'{"body":'):-1]
            assert hashlib.sha256(body).hexdigest() == state['BodySHA256']
            receipts[call] = dict(task=a['task']['native_id'], assignment=a['id'], thread=state['Thread'],
                                  native_turn=state['Turn'], room_turn=attempt['execution']['turn'],
                                  page=attempt['page_id'], body_sha256=state['BodySHA256'], body_bytes=len(body))


def archived(assignments, count):
    # Local settlement precedes the dispatcher's separate retirement transaction.
    return len(assignments) == count and all(a['phase'] == 'archived' for a in assignments)


def check_receipts(assignments, receipts, count):
    assert archived(assignments, count)
    assert {a['id'] for a in assignments} == {r['assignment'] for r in receipts.values()}
    pairs = {(r['assignment'], r['thread']) for r in receipts.values()}
    assert len(pairs) == count and len({thread for _, thread in pairs}) == count
    assert all(r['thread'] and r['native_turn'] for r in receipts.values())
    assert len({r['page'] for r in receipts.values()}) == len(receipts)


def check_workers(view, receipts, count):
    check_receipts(view['assignments'], receipts, count)
    assert {e['assignment']['id'] for e in view['executions']} == {a['id'] for a in view['assignments']}
    for e in view['executions']:
        assert e['managed_commit'] and e['local_settled']
        assert not e.get('claim') and not e.get('handoff')
        assert len(e['code_merges']) == 1 and e['code_completion']['source_completed']
        checks = e['delivery']['author_checks']
        assert any(c['required'] and c['result'] == 'passed' and c['commit'] == e['delivery']['commit'] for c in checks)
