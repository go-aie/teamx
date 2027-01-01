import * as fs from 'node:fs';
import * as os from 'node:os';
import * as p from 'node:path';
import { createHash } from 'node:crypto';
import { fileURLToPath } from 'node:url';
import { hash, json, must, run, writeJSON } from './package-lib.mjs';
import { checkVerification, releasePlan, withInspectedCandidate } from './package-release.mjs';
import { hasDependency, readDeliveryPolicy } from './package-profiles.mjs';
import { stageWorker, workerArchive, workerInstaller, workerTargets } from './package-worker-release.mjs';
import { releaseBatch } from './package-release-source.mjs';

const root = p.resolve(p.dirname(fileURLToPath(import.meta.url)), '..');
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const digest = path => hash(fs.readFileSync(path));
const positive = n => /^[1-9]\d*$/.test(String(n)) && Number.isSafeInteger(Number(n));
const ownerRepo = repo => /^[\w.-]+\/[\w.-]+$/.test(repo || '');
function releaseNotes(sourceRoot, version) {
  const relative = `docs/releases/${version}.md`, file = p.join(sourceRoot, relative);
  let notes;
  try {
    must(fs.lstatSync(file).isFile(), `Release notes must be a regular file: ${relative}`);
    notes = fs.readFileSync(file, 'utf8');
  } catch (error) {
    if (error.code === 'ENOENT') throw Error(`Missing release notes: ${relative}. Generate and commit this file before tagging.`);
    throw error;
  }
  must(notes.trim().length > 0, `Release notes are empty: ${relative}. Write and commit the release notes before tagging.`);
  return notes;
}
function releaseInstaller(sourceRoot, context, file = 'install.sh') {
  must(ownerRepo(context.repository) && /^v\d+\.\d+\.\d+$/.test(context.version), 'Invalid installer release identity');
  return fs.readFileSync(p.join(sourceRoot, 'packaging', file), 'utf8')
    .replace('@TEAMX_VERSION@', context.version).replace('@TEAMX_REPOSITORY@', context.repository);
}
export const candidateName = (version, row, attempt) => `candidate-${version}-${row.target}-${row.profile}-${attempt}`;
export const verificationName = (version, row, attempt) => `candidate-verification-${version}-${row.target}-${row.profile}-${attempt}`;

// A non-404 failure is never evidence that a release or tag does not exist.
export async function githubRequest(repository, endpoint, { method = 'GET', body, missing = false } = {}) {
  must(ownerRepo(repository), 'Invalid GitHub repository');
  must(process.env.GH_TOKEN, 'GH_TOKEN is required');
  const response = await fetch(`https://api.github.com/repos/${repository}/${endpoint}`, {
    method, headers: { Authorization: `Bearer ${process.env.GH_TOKEN}`, Accept: 'application/vnd.github+json',
      'X-GitHub-Api-Version': '2022-11-28', ...(body ? { 'Content-Type': 'application/json' } : {}) },
    ...(body ? { body: JSON.stringify(body) } : {}), signal: AbortSignal.timeout(60000)
  });
  if (response.status === 404 && missing) return undefined;
  must(response.ok, `GitHub ${method} ${endpoint} failed (HTTP ${response.status})`);
  return response.json();
}

async function list(repository, endpoint, field, api = githubRequest) {
  const result = [];
  for (let page = 1; ; page++) {
    const response = await api(repository, `${endpoint}?per_page=100&page=${page}`);
    const entries = field ? response[field] : response;
    must(Array.isArray(entries), 'Invalid GitHub listing');
    result.push(...entries);
    if (entries.length < 100) return result;
  }
}

function buildsWorker(row) {
  return row.profile === 'core' && workerTargets.includes(row.target);
}

// Use the active tag run. Upstream job success is enforced by workflow needs;
// this running workflow cannot yet have a completed-success API result.
export function releaseContext(sourceRoot = root, env = process.env) {
  const version = env.GITHUB_REF?.replace(/^refs\/tags\//, '');
  const plan = releasePlan(sourceRoot, version);
  const batch = releaseBatch(env);
  must(batch && ownerRepo(env.GITHUB_REPOSITORY) && env.GITHUB_EVENT_NAME === 'push' &&
    env.GITHUB_REF === `refs/tags/${version}` && env.GITHUB_SHA === plan.commit &&
    env.GITHUB_WORKFLOW_REF === `${env.GITHUB_REPOSITORY}/.github/workflows/release.yml@${env.GITHUB_REF}`,
    'Publication requires the current release tag workflow at the exact source commit');
  releaseNotes(sourceRoot, version);
  for (const row of plan.matrix.include) row.worker = buildsWorker(row);
  return { ...plan, context: { repository: env.GITHUB_REPOSITORY, version, commit: plan.commit, workflow: '.github/workflows/release.yml', ...batch } };
}

function checkContext(context, sourceRoot) {
  must(ownerRepo(context.repository) && context.workflow === '.github/workflows/release.yml' && Number.isSafeInteger(context.run_id) && positive(context.run_id) &&
    Number.isSafeInteger(context.run_attempt) && positive(context.run_attempt), 'Invalid release context');
  const plan = releasePlan(sourceRoot, context.version);
  must(plan.commit === context.commit, 'Release context commit differs');
  return plan.matrix.include;
}

// No target code is executed here. Each target has already run its native
// smoke checks; the release host rechecks all bytes, identities and CI reports.
export function assembleRelease(candidates, verifications, context, output, sourceRoot = root, job = context) {
  const matrix = checkContext(context, sourceRoot);
  must(job?.run_id === context.run_id && Number.isSafeInteger(job.run_attempt) &&
    job.run_attempt >= context.run_attempt, 'Assembly does not belong to this release batch');
  const notes = releaseNotes(sourceRoot, context.version);
  const lock = json(p.join(sourceRoot, 'packaging/dependencies.lock.json'));
  const policy = readDeliveryPolicy(sourceRoot, lock);
  must(matrix.every(row => !hasDependency(row.profile, 'git', lock, undefined, policy) || !lock.targets[row.target].blockers.includes('git_tls_runtime')),
    'Linux full Git TLS runtime remains blocked');
  const expectedCandidates = matrix.map(row => candidateName(context.version, row, context.run_attempt)).sort();
  const expectedVerifications = matrix.map(row => verificationName(context.version, row, context.run_attempt)).sort();
  must(same(fs.readdirSync(candidates).sort(), expectedCandidates), 'Candidate matrix incomplete or unexpected');
  must(same(fs.readdirSync(verifications).sort(), expectedVerifications), 'Verification matrix incomplete or unexpected');
  must(!fs.existsSync(output), 'Release output already exists');
  const temporary = fs.mkdtempSync(p.join(os.tmpdir(), 'teamx-release-stage-'));
  const stage = p.join(temporary, 'assets'), notices = p.join(temporary, 'licenses');
  const records = [];
  // Each staged asset is written once. Do not share these digests across
  // transport, publication or recovery boundaries.
  const sums = new Map();
  function stagedDigest(name) {
    if (!sums.has(name)) sums.set(name, digest(p.join(stage, name)));
    return sums.get(name);
  }
  try {
    fs.mkdirSync(stage); fs.mkdirSync(notices);
    for (const row of matrix) {
      const dir = p.join(candidates, candidateName(context.version, row, context.run_attempt));
      withInspectedCandidate(dir, row.target, row.profile, context.commit, context.version, sourceRoot, (receipt, bundle) => {
        must(same(json(p.join(dir, 'candidate.json')), receipt), 'Candidate receipt differs at aggregation');
        const reportDir = p.join(verifications, verificationName(context.version, row, context.run_attempt));
        const worker = buildsWorker(row);
        const expected = ['verification.json'];
        if (worker) expected.push(workerArchive(row.target), workerArchive(row.target) + '.sha256');
        must(same(fs.readdirSync(reportDir).sort(), expected.sort()), 'Unexpected CI verification files');
        const verification = checkVerification(receipt, json(p.join(reportDir, 'verification.json')),
          context, sourceRoot, job.run_attempt);
        // The Worker is built by this archive's verification job.
        if (worker) stageWorker(reportDir, stage, row.target,
          { ...context, run_attempt: verification.verification_attempt }, sourceRoot);
        const verificationFile = receipt.archive.replace('.tar.gz', '-verification.json');
        writeJSON(p.join(stage, verificationFile), verification);
        fs.copyFileSync(p.join(dir, receipt.archive), p.join(stage, receipt.archive));
        fs.copyFileSync(p.join(dir, receipt.archive + '.sha256'), p.join(stage, receipt.archive + '.sha256'));
        must(stagedDigest(receipt.archive) === receipt.archive_sha256, 'Staged archive digest mismatch');
        must(fs.readFileSync(p.join(stage, receipt.archive + '.sha256'), 'utf8') ===
          `${receipt.archive_sha256}  ${receipt.archive}\n`, 'Staged checksum mismatch');
        for (const file of ['LICENSE', 'README.zh.md']) must(fs.statSync(p.join(bundle, file)).isFile(), `Missing release material: ${file}`);
        const thirdParty = p.join(bundle, 'THIRD_PARTY_NOTICES');
        must(fs.statSync(thirdParty).isDirectory(), 'Missing third-party notices');
        const licenseDirectory = p.join(notices, `${row.target}-${row.profile}`);
        fs.mkdirSync(licenseDirectory);
        fs.copyFileSync(p.join(bundle, 'LICENSE'), p.join(licenseDirectory, 'LICENSE'));
        // Full Git corresponding sources remain in each original bundle; don't
        // duplicate their large trees in the combined notice archive.
        fs.cpSync(thirdParty, p.join(licenseDirectory, 'THIRD_PARTY_NOTICES'), {
          recursive: true, filter: path => path !== p.join(thirdParty, 'git-source')
        });
        records.push({ target: row.target, profile: row.profile, archive: receipt.archive,
          archive_sha256: receipt.archive_sha256, manifest_sha256: verification.manifest_sha256,
          verification: verificationFile, verification_sha256: stagedDigest(verificationFile),
          signing: row.target.startsWith('darwin-') ? receipt.security.signing.mode : 'not_applicable',
          licenses: `${row.target}-${row.profile}/` });
      });
    }
    fs.writeFileSync(p.join(notices, 'README.zh.md'), '各目标的许可文本与部署材料见对应目录。full 的完整 Git 对应源码与构建材料保留在原发行归档的 THIRD_PARTY_NOTICES/git-source/ 中；其他依赖的许可也保留在各归档运行时目录。\n');
    run('tar', ['-czf', p.join(stage, 'LICENSES.tar.gz'), '-C', temporary, 'licenses'], { env: { ...process.env, COPYFILE_DISABLE: '1' } });
    fs.copyFileSync(p.join(sourceRoot, 'docs/installation.zh.md'), p.join(stage, 'README.zh.md'));
    fs.writeFileSync(p.join(stage, 'install.sh'), releaseInstaller(sourceRoot, context), { mode: 0o755 });
    fs.writeFileSync(p.join(stage, 'install-worker.sh'),
      workerInstaller(releaseInstaller(sourceRoot, context, 'install-worker.sh'), stagedDigest), { mode: 0o755 });
    fs.writeFileSync(p.join(stage, 'release-notes.md'), notes);
    writeJSON(p.join(stage, 'release.json'), { schema_version: 2, kind: 'github_release', context,
      installer: { file: 'install.sh', sha256: stagedDigest('install.sh') },
      dependency_lock_sha256: digest(p.join(sourceRoot, 'packaging/dependencies.lock.json')), bundles: records,
      assets: fs.readdirSync(stage).sort().map(file => ({ file, sha256: stagedDigest(file) })) });
    const files = fs.readdirSync(stage).sort();
    fs.writeFileSync(p.join(stage, 'SHA256SUMS'), files.map(name => `${stagedDigest(name)}  ${name}\n`).join(''));
    fs.mkdirSync(p.dirname(output), { recursive: true });
    fs.cpSync(stage, output, { recursive: true, errorOnExist: true, force: false });
    return { checksums_sha256: digest(p.join(output, 'SHA256SUMS')), bundles: records.length };
  } finally { fs.rmSync(temporary, { recursive: true, force: true }); }
}

export function checkReleaseDirectory(directory, context, expectedSeal, sourceRoot = root) {
  const matrix = checkContext(context, sourceRoot);
  must(/^[a-f0-9]{64}$/.test(expectedSeal) && digest(p.join(directory, 'SHA256SUMS')) === expectedSeal, 'Release checksum seal differs');
  const entries = fs.readFileSync(p.join(directory, 'SHA256SUMS'), 'utf8').trimEnd().split('\n').map(line => {
    const match = /^([a-f0-9]{64})  ([A-Za-z0-9][A-Za-z0-9._-]*)$/.exec(line);
    must(match, 'Unsafe release checksum entry');
    return { sha256: match[1], name: match[2] };
  });
  const names = entries.map(e => e.name);
  must(new Set(names).size === names.length && !names.includes('SHA256SUMS') &&
    same(fs.readdirSync(directory).sort(), [...names, 'SHA256SUMS'].sort()), 'Release contains missing or unexpected assets');
  for (const name of [...names, 'SHA256SUMS']) must(fs.lstatSync(p.join(directory, name)).isFile(), 'Release asset is not a regular file');
  for (const entry of entries) must(digest(p.join(directory, entry.name)) === entry.sha256, `Release asset changed: ${entry.name}`);
  const verified = new Map(entries.map(e => [e.name, e.sha256]));
  const report = json(p.join(directory, 'release.json'));
  must(fs.readFileSync(p.join(directory, 'install.sh'), 'utf8') === releaseInstaller(sourceRoot, context) &&
    report.installer?.file === 'install.sh' && report.installer.sha256 === verified.get('install.sh'),
    'Release installer differs from accepted source/version/repository');
  must(fs.readFileSync(p.join(directory, 'release-notes.md'), 'utf8') === releaseNotes(sourceRoot, context.version),
    `Release notes differ from tagged source: docs/releases/${context.version}.md`);
  must(report.schema_version === 2 && report.kind === 'github_release' && same(report.context, context) &&
    report.dependency_lock_sha256 === digest(p.join(sourceRoot, 'packaging/dependencies.lock.json')) &&
    same(report.bundles.map(r => `${r.target}/${r.profile}`).sort(), matrix.map(r => `${r.target}/${r.profile}`).sort()),
    'Release identity/matrix differs');
  must(fs.readFileSync(p.join(directory, 'install-worker.sh'), 'utf8') ===
    workerInstaller(releaseInstaller(sourceRoot, context, 'install-worker.sh'), name => verified.get(name)),
    'Worker installer differs from accepted source or archives');
  const expectedNames = ['install.sh', 'install-worker.sh',
    ...workerTargets.flatMap(target => [workerArchive(target), workerArchive(target) + '.sha256']),
    'README.zh.md', 'LICENSES.tar.gz', 'release-notes.md', 'release.json',
    ...report.bundles.flatMap(r => [r.archive, r.archive + '.sha256', r.verification])].sort();
  must(same(names.slice().sort(), expectedNames), 'Release asset matrix differs');
  must(same(report.assets, entries.filter(e => e.name !== 'release.json').map(e => ({ file: e.name, sha256: e.sha256 }))),
    'Release asset index differs');
  for (const record of report.bundles) {
    const stem = `teamx-${context.version}-${record.target}-${record.profile}`;
    must(record.archive === stem + '.tar.gz' && record.verification === stem + '-verification.json' &&
      record.archive_sha256 === verified.get(record.archive) &&
      record.verification_sha256 === verified.get(record.verification), 'Release bundle index differs');
  }
  return [...entries, { name: 'SHA256SUMS', sha256: expectedSeal }];
}

async function remoteTag(context, api) {
  let ref = await api(context.repository, `git/ref/tags/${context.version}`), object = ref.object;
  for (let depth = 0; object?.type === 'tag' && depth < 8; depth++)
    object = (await api(context.repository, `git/tags/${object.sha}`)).object;
  must(object?.type === 'commit' && object.sha === context.commit, 'Remote tag moved or differs from accepted source');
}

async function remoteDigest(repository, asset) {
  const response = await fetch(`https://api.github.com/repos/${repository}/releases/assets/${asset.id}`, {
    headers: { Authorization: `Bearer ${process.env.GH_TOKEN}`, Accept: 'application/octet-stream',
      'X-GitHub-Api-Version': '2022-11-28' }, signal: AbortSignal.timeout(10 * 60000)
  });
  must(response.ok && !response.headers.get('content-type')?.includes('json'), 'Cannot download uploaded release asset');
  const hash = createHash('sha256');
  for await (const chunk of response.body) hash.update(chunk);
  return hash.digest('hex');
}

// Injectable transport permits failure/recovery tests without creating a remote
// Release. No clobber: only a draft bearing this exact checksum seal can resume.
export async function publishRelease(directory, context, seal, { sourceRoot = root, api = githubRequest,
  downloadHash = remoteDigest, upload = (version, paths, repository) =>
    run('gh', ['release', 'upload', version, '--repo', repository, '--', ...paths], { stdio: 'inherit' }) } = {}) {
  const entries = checkReleaseDirectory(directory, context, seal, sourceRoot);
  await remoteTag(context, api);
  const marker = `<!-- teamx-assets:${seal} -->`;
  const body = fs.readFileSync(p.join(directory, 'release-notes.md'), 'utf8') + `\n<!-- teamx-release:${context.commit} -->\n${marker}\n`;
  // The tag endpoint only finds published releases. Listing with the publish
  // token includes drafts too; exhaust every page before deciding to create.
  const matches = (await list(context.repository, 'releases', undefined, api))
    .filter(release => release.tag_name === context.version);
  must(matches.length <= 1, 'Multiple releases exist for this tag; refusing ambiguous recovery');
  let release = matches[0];
  if (release) must(release.draft === true && release.tag_name === context.version && release.body === body,
    'Existing release is published or belongs to different accepted assets; refusing overwrite');
  else release = await api(context.repository, 'releases', { method: 'POST', body: {
    tag_name: context.version, target_commitish: context.commit, name: context.version, body, draft: true, prerelease: false
  } });
  must(positive(release.id) && release.draft === true && release.tag_name === context.version, 'Invalid draft release response');
  const verifyRemote = async () => {
    const assets = await list(context.repository, `releases/${release.id}/assets`, undefined, api);
    must(new Set(assets.map(a => a.name)).size === assets.length && assets.every(a => entries.some(e => e.name === a.name)),
      'Remote draft contains duplicate or unexpected assets');
    // Drain outstanding reads on failure before returning control to a retry.
    const limit = 3;
    for (let i = 0; i < assets.length; i += limit) {
      const results = await Promise.allSettled(assets.slice(i, i + limit).map(async asset => {
        const expected = entries.find(e => e.name === asset.name);
        must(asset.state === 'uploaded' && asset.size === fs.statSync(p.join(directory, asset.name)).size &&
          (!asset.digest || asset.digest === `sha256:${expected.sha256}`) &&
          await downloadHash(context.repository, asset) === expected.sha256, `Remote asset bytes differ: ${asset.name}`);
      }));
      const failure = results.find(result => result.status === 'rejected');
      if (failure) throw failure.reason;
    }
    return assets;
  };
  const existing = await verifyRemote();
  const missing = entries.filter(e => !existing.some(a => a.name === e.name));
  if (missing.length) await upload(context.version, missing.map(e => p.join(directory, e.name)), context.repository);
  checkReleaseDirectory(directory, context, seal, sourceRoot);
  must((await verifyRemote()).length === entries.length, 'Remote release matrix/assets incomplete');
  await remoteTag(context, api);
  const result = await api(context.repository, `releases/${release.id}`, { method: 'PATCH', body: { draft: false, make_latest: 'true' } });
  must(result.id === release.id && result.draft === false && result.tag_name === context.version, 'Release publication not confirmed');
  return { id: result.id, version: context.version, checksums_sha256: seal, assets: entries.length, status: 'published' };
}

if (process.argv[1] && fs.existsSync(process.argv[1]) && fs.realpathSync(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    const [command, ...args] = process.argv.slice(2);
    if (command === 'plan' && args.length === 1) {
      const plan = releaseContext();
      must(!fs.existsSync(args[0]), 'Publication context already exists');
      writeJSON(args[0], plan.context);
      if (process.env.GITHUB_OUTPUT) fs.appendFileSync(process.env.GITHUB_OUTPUT,
        Object.entries(plan).map(([k, v]) => `${k}=${typeof v === 'object' ? JSON.stringify(v) : v}\n`).join(''));
    } else if (command === 'assemble' && args.length === 4) {
      const job = releaseBatch();
      must(job, 'CI build batch is required for assembly');
      const result = assembleRelease(args[0], args[1], json(args[2]), args[3], root, job);
      if (process.env.GITHUB_OUTPUT) fs.appendFileSync(process.env.GITHUB_OUTPUT, `checksums_sha256=${result.checksums_sha256}\n`);
      console.log(JSON.stringify(result));
    } else if (command === 'publish' && args.length === 3) {
      console.log(JSON.stringify(await publishRelease(args[0], json(args[1]), args[2])));
    } else throw Error('Usage: package-publish.mjs plan CONTEXT | assemble CANDIDATES VERIFICATIONS CONTEXT OUTPUT | publish ASSETS CONTEXT CHECKSUMS_SHA256');
  } catch (error) { console.error(`Publication failed: ${error.message}`); process.exitCode = 1; }
}
