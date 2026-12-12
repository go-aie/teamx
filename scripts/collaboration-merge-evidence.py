#!/usr/bin/env python3
"""Read M4's pinned DSH v4 journals; export counts and private audit references.

Run after the isolated archive process has stopped. No prompts or credentials
are printed. Model steps count the DSH journal boundary; provider-internal HTTP
retries are not independently observable through this interface.
"""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import re
import subprocess


def extract(output, all_calls=None):
    report = json.loads((output / 'report.json').read_text())
    room = report.get('room')
    view_path = output / 'restart-view.json'
    if not view_path.exists():
        view_path = output / 'latest-view.json'
    view = json.loads(view_path.read_text()) if view_path.exists() else {}
    lead = view.get('scope', {}).get('lead', {}).get('membership_id')
    roles = {}
    for e in view.get('executions', []):
        roles[e['assignment']['worker']['membership_id']] = 'integration_worker' if e['assignment']['task'] == view['scope']['integration'] else 'ordinary_worker'
    if lead:
        roles[lead] = 'lead'
    counts = {}
    journals, technical, lead_calls = [], [], []
    mutation = re.compile(r"\bcollaboration(?:\s+|/|[\"']\s*,\s*[\"'])(acceptance|merge|finish|request_changes)\b")
    for journal in sorted((output / 'data/rooms').glob('*/agents/*/session.json.dsh*/home/sessions/*/*/session.v4.jsonl.zstd')):
        # Resolve from path components instead of assuming session directory names.
        parts = journal.relative_to(output).parts
        membership = parts[parts.index('agents') + 1]
        role = roles.get(membership, 'source_or_other')
        raw = subprocess.check_output(['zstd', '-dc', str(journal)])
        rows = [json.loads(line) for line in raw.splitlines()]
        assert rows and rows[0].get('version') == 4, 'pinned DSH v4 journal required'
        c = counts.setdefault(role, Counter())
        calls = {}
        steps, replies, turns = set(), set(), set()
        for row in rows:
            data, kind = row.get('data', {}), row.get('type')
            if kind == 'turn/start':
                turns.add(data['turn'])
            if kind == 'step/start':
                steps.add((data['turn'], data['step']))
            if kind == 'assistant/message':
                key = (data['turn'], data['step'])
                if key not in replies:
                    replies.add(key)
                    for k, v in data.get('usage', {}).items():
                        if isinstance(v, int):
                            c[k] += v
            if kind == 'tool/call':
                args = data.get('arguments', {})
                if isinstance(args, str):
                    args = json.loads(args)
                calls[data['callId']] = {'role': role, 'journal': str(journal.relative_to(output)), 'id': data['callId'], 'turn': data['turn'], 'time': row['time'], 'name': data['name'], 'arguments': args}
                c['tool_calls'] += 1
            if kind == 'tool/result':
                msg = data.get('message', {})
                if msg.get('toolCallId') in calls:
                    calls[msg['toolCallId']]['output'] = '\n'.join(b.get('text', '') for b in msg.get('content', []) if isinstance(b, dict))
        c['turns'] += len(turns)
        c['model_steps_started'] += len(steps)
        c['model_responses'] += len(replies)
        journals.append({'path': str(journal.relative_to(output)), 'role': role, 'sha256': hashlib.sha256(journal.read_bytes()).hexdigest(), 'model_steps_started': len(steps), 'model_responses': len(replies)})
        if all_calls is not None:
            all_calls.extend(calls.values())
        if role == 'lead':
            for call in calls.values():
                lead_calls.append(call)
                command = call['arguments'].get('command', '')
                if mutation.search(command):
                    technical.append(call)
    leaves = [e for e in view.get('executions', []) if e['assignment']['task'] != view['scope']['integration']]
    return {'journey_status': report['status'], 'merge_mode': report.get('merge_mode'), 'elapsed_seconds': report.get('elapsed_seconds'), 'counts_by_role': {k: dict(v) for k, v in counts.items()}, 'journals': journals,
            'ordinary_technical_acceptances': sum(len(e.get('acceptances', [])) for e in leaves),
            'ordinary_merge_basis': [e['code_merges'][-1].get('basis') for e in leaves if e.get('code_merges')],
            'lead_technical_tool_calls_for_review': len(technical),
            'boundary': 'DSH model steps and available usage; provider internal HTTP retries unknown. Technical candidates include literal CLI and Python argv forms; inspect ALL lead-tool-calls-private.json as well as filtered candidates to assign leaf, final and exceptional calls. Dynamic aliases are not automatically classified. Receipts alone do not prove zero attempted calls.'}, technical, lead_calls


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('journey', type=Path)
    parser.add_argument('--all-tools', action='store_true', help='Also export private tool arguments and results for every role')
    args = parser.parse_args()
    output = args.journey.resolve()
    all_calls = [] if args.all_tools else None
    summary, technical, lead_calls = extract(output, all_calls)
    files = [('model-evidence.json', summary), ('lead-technical-calls-private.json', technical), ('lead-tool-calls-private.json', lead_calls)]
    if all_calls is not None:
        files.append(('all-tool-calls-private.json', all_calls))
    for name, value in files:
        path = output / name
        with path.open('x') as stream:
            json.dump(value, stream, ensure_ascii=False, indent=2)
            stream.write('\n')
        path.chmod(0o600)
    print(json.dumps({k: summary[k] for k in ['journey_status', 'merge_mode', 'counts_by_role', 'ordinary_technical_acceptances', 'lead_technical_tool_calls_for_review']}, ensure_ascii=False))


if __name__ == '__main__':
    main()
