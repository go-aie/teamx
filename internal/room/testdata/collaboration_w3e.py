"""Two selected Macs and an unselected control connection on the isolated gateway."""
from collections import Counter
import json
import time


def grants(out):
    snapshots = (json.loads(p.read_text()) for p in (out/'data').glob('worker-grant*.json'))
    return {s['Device']: s for s in snapshots}


def preflight(out, env, report):
    devices = grants(out)
    expected = env['TEAMX_WORKER_ALLOW'].split(',')
    assert len(expected) == 3
    if not all(devices.get(d, {}).get('Report') for d in expected):
        return False
    for d, arch, limit in zip(expected, ['amd64', 'arm64', 'arm64'], [1, 2, 1]):
        h = devices[d]['Hello']
        assert (h['OS'], h['Arch'], h['MaxWorkers']) == ('darwin', arch, limit)
        r = devices[d]['Report']
        assert not r['Failure'] and r['Version'] == '0.178.0' and r['Model'] == 'gpt-6.1-sol'
    report['gateway_workers'] = [dict(device=d[:12], arch=devices[d]['Hello']['Arch'],
                                      limit=devices[d]['Hello']['MaxWorkers']) for d in expected]
    return True


class DualJourney:
    def __init__(self, out, q, report):
        self.out, self.q = out, q
        self.drop = out/'drop'
        self.limits = dict(zip(q['selected_devices'], [1, 2]))
        self.bindings = {}
        self.events = report['device_events'] = []
        self.offline = None
        self.resumed = False
        self.overlap = False
        self.last = None

    def record(self, event, **data):
        self.events.append(dict(event=event, at=time.time(), **data))

    def observe(self, v):
        records = json.loads((self.out/'data/rooms'/v['room_id']/'collaboration/members.json').read_text())['assignments']
        active = [r for r in records if r['phase'] != 'archived']
        usage = Counter(r['device'] for r in active)
        assert len(active) <= 2 and all(n <= self.limits[d] for d, n in usage.items())
        assert len({r['task']['native_id'] for r in records}) == len(records)
        for r in records:
            binding = r['prepare_id'], r['device'], r['worker']['membership_id']
            assert self.bindings.setdefault(r['id'], binding) == binding
        state = [(r['task']['native_id'], r['id'][:10], r['device'][:12], r['prepare_id'][:10], r['phase']) for r in records]
        if state != self.last:
            self.record('roster', assignments=state)
            self.last = state
        devices = grants(self.out)
        running = {}
        for d, s in devices.items():
            if d not in self.limits:
                assert not s.get('Turns')
            for op, turn in (s.get('Turns') or {}).items():
                if turn['Claimed'] and not turn['Done']:
                    running[d] = op[:12]
        if len(running) == 2 and not self.overlap:
            self.record('overlap', operations={d[:12]: op for d, op in running.items()})
            self.overlap = True
        if self.resumed:
            return not running and any(e.get("delivery") and e["assignment"]["id"] == records[2]["id"] for e in v.get("executions", []))
        if not v['progress']['pending_answers']:
            return self.resumed
        beta, = [r for r in active if r['task']['native_id'] == str(self.q['tasks'][1])]
        d = beta['device']
        label = v.get('assignment_devices', {}).get(beta['id'], '')
        if not self.offline:
            if d in running or not devices[d].get('Turns'):
                return False
            assert len(records) == 2 and [r['device'] for r in records] == sorted(self.limits)
            self.offline = d
            self.drop.write_text(d)
            self.record('disconnect', device=d[:12])
        elif self.drop.exists():
            if '离线' in label and len(records) == 2 and not any(e['event']=='offline' for e in self.events):
                self.record('offline', device=d[:12])
            if len(records) == 3:
                third = records[2]
                assert any(e['event']=='offline' for e in self.events)
                assert third['device'] != d and '离线' in label
                if third['device'] in running:
                    self.record('new_turn_while_offline', assignment=third['id'][:10])
                    self.drop.unlink()
        elif label and '离线' not in label and d[:10] in label:
            assert len(records) >= 3 and any(e['event'] == 'new_turn_while_offline' for e in self.events), 'device reconnected before Gamma started'
            self.record('reconnected', device=d[:12])
            self.resumed = True
        # Avoid interrupting a peer's live author turn with the global pause.
        return False

    def finish(self, members):
        assert self.overlap and self.resumed and len(self.bindings) == 4
        for r in members['assignments']:
            assert r['phase'] == 'archived'
            assert self.bindings[r['id']] == (r['prepare_id'], r['device'], r['worker']['membership_id'])
        assert not any(s.get('Turns') for s in grants(self.out).values())
        self.record('settled', occupied=0)
