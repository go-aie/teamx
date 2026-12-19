import * as fs from 'node:fs';
import * as p from 'node:path';
import * as os from 'node:os';
import { extract, hash, json, must } from './package-lib.mjs';

// Only these native combinations have completed cross-machine collaboration.
export const workerTargets = ['darwin-arm64', 'darwin-amd64', 'linux-amd64', 'linux-arm64'];
export const workerArchive = target => 'teamx-worker-' + target + '.tar.gz';

export function workerProtocol(root) {
  const source = fs.readFileSync(p.join(root, 'internal/collaboration/workerlink/link.go'), 'utf8');
  const protocol = Number(source.match(/^const Protocol = (\d+)$/m)?.[1]);
  must(protocol > 0, 'Missing Worker protocol');
  return protocol;
}

export function workerInstaller(template, digest) {
  must(template.includes('# @WORKER_DIGESTS@'), 'Missing Worker installer digest placeholder');
  const cases = workerTargets.map(target => {
    const sum = digest(workerArchive(target));
    must(/^[a-f0-9]{64}$/.test(sum), 'Missing Worker archive checksum');
    return `${target}) expected=${sum} ;;`;
  });
  return template.replace('# @WORKER_DIGESTS@', cases.join('\n      '));
}

export function stageWorker(directory, stage, target, context, root) {
  const name = workerArchive(target);
  const archive = p.join(stage, name);
  for (const file of [name, name + '.sha256']) {
    const source = p.join(directory, file);
    must(fs.lstatSync(source).isFile(), 'Expected regular Worker file');
    fs.copyFileSync(source, p.join(stage, file));
  }
  const sum = hash(fs.readFileSync(archive));
  must(fs.readFileSync(archive + '.sha256', 'utf8') === `${sum}  ${name}\n`, 'Worker archive checksum mismatch');
  const temp = fs.mkdtempSync(p.join(os.tmpdir(), 'worker-inspect-'));
  try {
    extract(archive, temp);
    const stem = 'teamx-worker-' + target, dir = p.join(temp, stem);
    const files = ['LICENSE', 'README.txt', 'manifest.json', 'teamx-worker'];
    must(fs.readdirSync(temp).join() === stem && fs.lstatSync(dir).isDirectory() &&
      fs.readdirSync(dir).sort().join() === files.join() && files.every(file => fs.lstatSync(p.join(dir, file)).isFile()),
      'Unexpected Worker release contents');
    const m = json(p.join(dir, 'manifest.json'));
    must(m.channel === 'release' && m.target === target && m.version === context.version && m.commit === context.commit &&
      m.dirty === false && m.protocol === workerProtocol(root) && m.build?.run_id === context.run_id &&
      m.build.run_attempt === context.run_attempt, 'Worker release identity mismatch');
    const binary = p.join(dir, 'teamx-worker');
    fs.accessSync(binary, fs.constants.X_OK);
    must(hash(fs.readFileSync(binary)) === m.binary_sha256, 'Worker binary checksum mismatch');
  } finally { fs.rmSync(temp, { recursive: true, force: true }); }
}
