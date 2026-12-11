"""Private P4 context/usage accounting from complete DSH v4 journals (Python 3.14+).

Reuses the S4 tool extractor. Measures newly logged text and request headers,
not retransmitted conversation bytes or fees. Expanded CLI commands and model
instruction compliance still require review of the full private tool records.
"""
import argparse
from collections import Counter
from compression import zstd
import hashlib
import json
from pathlib import Path

from collaboration_simplification_evidence import extract


def encoded(value):
    return len(json.dumps(value, ensure_ascii=False).encode())


def context_metrics(journal):
    rows = [json.loads(line) for line in zstd.open(journal, 'rt')]
    if rows[0].get('version') != 4:
        raise ValueError('DSH v4 journal required')
    text_bytes, usage = Counter(), Counter()
    headers, seen = [], set()
    for row in rows:
        kind, data = row['type'], row.get('data', {})
        if kind in ('user/message', 'system/message'):
            message = data.get('message', data)
            source = message.get('source', {}).get('kind', 'unspecified')
            text_bytes[source] += sum(len(block.get('text', '').encode()) for block in message.get('content', []))
        elif kind == 'request/header':
            tools = data['header'].get('tools', [])
            headers.append({'tools': len(tools), 'definition_bytes': encoded(tools),
                            'schema_bytes': sum(encoded(tool.get('parameters', {})) for tool in tools)})
        elif kind == 'assistant/message':
            message_id = data.get('message', {}).get('id')
            if not message_id:
                raise ValueError('assistant usage cannot be deduplicated without message.id')
            if message_id not in seen:
                seen.add(message_id)
                usage.update(data.get('usage', {}))
    saved_instructions = None
    captured_instructions = None
    instructions_path = journal.parents[3] / 'AGENTS.md'
    if journal.name == 'session.v4.jsonl.zstd' and instructions_path.is_file():
        instructions = instructions_path.read_bytes()
        saved_instructions = {'bytes': len(instructions), 'sha256': hashlib.sha256(instructions).hexdigest(),
                              'source': 'saved DSH_HOME/AGENTS.md'}
    elif journal.name.startswith('native-session-'):
        # The MemberAgent fixture retains its journal after temporary service
        # cleanup and separately captures each actual dsh.Open Options input.
        report = json.loads((journal.parent / 'report.json').read_text())
        index = int(journal.stem.split('-')[-1].split('.')[0]) - 1
        instructions = report.get('instructions', [])
        if index < len(instructions):
            body = instructions[index].encode()
            captured_instructions = {'bytes': len(body), 'sha256': hashlib.sha256(body).hexdigest(),
                                     'source': 'captured actual dsh.Open Options.Instructions; saved file not retained'}
    return {'saved_instructions': saved_instructions, 'new_text_bytes_by_source': dict(text_bytes),
            'captured_instructions': captured_instructions, 'request_headers': headers,
            'assistant_messages': len(seen), 'provider_usage': dict(usage)}


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    scope = parser.add_mutually_exclusive_group(required=True)
    scope.add_argument('--journey', type=Path)
    scope.add_argument('--sample', type=Path)
    parser.add_argument('--output', required=True, type=Path)
    args = parser.parse_args()
    root = (args.journey or args.sample).resolve()
    journals = None
    if args.sample:
        journals = list(root.rglob('session.v4.jsonl.zstd')) + list(root.glob('**/native-session-*.jsonl.zstd'))
        if len(set(journals)) != len(journals):
            raise ValueError('duplicate journal paths')
    summary, sessions, calls, commands = extract(root, journals)
    totals, usage, contexts = Counter(), Counter(), []
    header_bytes, instructions_bytes, captured_bytes, missing_instructions = 0, 0, 0, 0
    for session in sessions:
        metrics = context_metrics(root / session['journal'])
        contexts.append({'journal': session['journal'], **metrics})
        totals.update(metrics['new_text_bytes_by_source'])
        usage.update(metrics['provider_usage'])
        header_bytes += sum(header['definition_bytes'] for header in metrics['request_headers'])
        if metrics['saved_instructions'] is None and metrics['captured_instructions'] is None:
            missing_instructions += 1
        elif metrics['saved_instructions'] is not None:
            instructions_bytes += metrics['saved_instructions']['bytes']
        else:
            captured_bytes += metrics['captured_instructions']['bytes']
    args.output.mkdir(mode=0o700)
    values = {
        'summary.json': {'tools': summary, 'new_text_bytes_by_source': dict(totals),
                         'saved_instructions_bytes': instructions_bytes, 'captured_effective_instructions_bytes': captured_bytes,
                         'sessions_without_effective_instructions': missing_instructions,
                         'recorded_tool_definition_bytes': header_bytes, 'provider_usage': dict(usage),
                         'boundary': 'Each logged text event and header counted once, usage deduplicated by journal and message.id. Instructions injection can overlap saved Instructions; do not add them. CLI shell branches need manual audit. No byte-to-token or cost conversion.'},
        'contexts.json': contexts, 'tools-private.json': calls, 'cli-private.json': commands,
    }
    for name, value in values.items():
        path = args.output / name
        path.write_text(json.dumps(value, ensure_ascii=False, indent=2))
        path.chmod(0o600)
    print(json.dumps(values['summary.json']))
