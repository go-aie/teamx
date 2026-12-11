"""Read-only S4 evidence from complete pinned DSH v4 journals (Python 3.14+).

Run after the archive journey has settled. Output stays private. Literal CLI
occurrences count each command in a shell batch, but dynamic Python/loop calls
still require inspection of the saved complete tool records before reporting
actual command totals. No prompts, credentials or tool output reach stdout.
"""
import argparse
from collections import Counter
from compression import zstd
import json
from pathlib import Path
import re


def extract(root, journals=None):
    sessions, calls = [], []
    pattern = '*/agents/*/session.json.dsh*/home/sessions/*/*/session.v4.jsonl.zstd'
    for journal in sorted(journals if journals is not None else (root / 'data/rooms').glob(pattern)):
        with zstd.open(journal, 'rt') as stream:
            events = [json.loads(line) for line in stream]
        if events[0].get('version') != 4:
            raise ValueError('unexpected DSH journal version')
        by_id = {}
        for event in events:
            data = event.get('data', {})
            if event['type'] == 'tool/call':
                args = data.get('arguments', {})
                if isinstance(args, str):
                    args = json.loads(args)
                by_id[data['callId']] = {
                    'id': data['callId'], 'name': data['name'],
                    'turn': data['turn'], 'args': args,
                    'input_bytes': len(json.dumps(args, ensure_ascii=False).encode()),
                }
            elif event['type'] == 'tool/result':
                message = data['message']
                call = by_id.get(message.get('toolCallId'))
                if call:
                    output = '\n'.join(block.get('text', '') for block in message.get('content', []))
                    call.update(output=output, output_bytes=len(output.encode()),
                                error=message.get('isError', False))
        for call in by_id.values():
            call['journal'] = str(journal.relative_to(root))
            calls.append(call)
        sessions.append({'journal': str(journal.relative_to(root)),
                         'calls': len(by_id), 'cwd': events[0].get('cwd')})
    if not sessions:
        raise ValueError('no complete DSH journals found')
    commands = []
    for call in calls:
        if call['name'] != 'bash':
            continue
        command = call['args'].get('command', '')
        for match in re.finditer(r'(?:\$TEAMX_CLI|\$\{TEAMX_CLI\})["\x27]?\s+([a-z_-]+)(?:\s+([a-z_-]+))?', command):
            # T="$TEAMX_CLI" followed by a newline is a shell assignment,
            # not an invocation of the next line as a TeamX subcommand.
            if re.search(r'\b\w+=\s*$', command[:match.start()].rstrip('"\x27')):
                continue
            commands.append({'call_id': call['id'], 'command': ' '.join(match.groups(default='')).strip(),
                             'journal': call['journal']})
    summary = {
        'sessions': len(sessions), 'tool_calls': len(calls),
        'tool_names': dict(Counter(c['name'] for c in calls)),
        'input_bytes': sum(c['input_bytes'] for c in calls),
        'output_bytes': sum(c.get('output_bytes', 0) for c in calls),
        'incomplete_tools': sum('output' not in c for c in calls),
        'error_tools': sum(c.get('error', False) for c in calls),
        'literal_cli_occurrences': len(commands),
        'cli_commands': dict(Counter(c['command'] for c in commands)),
        'counting_boundary': 'Deduplicated by journal and callId; dynamic invocations need manual review. Bytes are normalized JSON args and complete tool text, not wire bytes or model tokens.',
    }
    return summary, sessions, calls, commands


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--journey', required=True, type=Path)
    parser.add_argument('--output', required=True, type=Path)
    args = parser.parse_args()
    summary, sessions, calls, commands = extract(args.journey.resolve())
    # Never overwrite the first run, including incomplete evidence.
    args.output.mkdir(mode=0o700)
    for name, value in [('summary.json', {'summary': summary, 'sessions': sessions}),
                        ('tools-private.json', calls), ('cli-private.json', commands)]:
        path = args.output / name
        with path.open('x') as stream:
            json.dump(value, stream, ensure_ascii=False, indent=2)
        path.chmod(0o600)
    print(json.dumps(summary))
