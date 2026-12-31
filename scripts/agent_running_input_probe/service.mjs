#!/usr/bin/env node
// Bounded service acceptance using the same locked installation as L0.
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import {createHash} from 'node:crypto';
import {createRequire} from 'node:module';
import {fileURLToPath} from 'node:url';
import {spawnSync} from 'node:child_process';

process.umask(0o077);
const here=path.dirname(fileURLToPath(import.meta.url));
const root=path.resolve(here,'../..');
const [mode,destination,...flags]=process.argv.slice(2);
assert.ok(['group','cli','upgrade','service','delivery'].includes(mode)&&destination&&flags.every(f=>f==='--real-model'||f==='--compile-only'),'service.mjs group|cli|upgrade|service|delivery NEW_OUTPUT_DIRECTORY [--real-model|--compile-only]');
const real=flags.includes('--real-model'),compileOnly=flags.includes('--compile-only');
if(compileOnly)assert.ok(path.isAbsolute(process.env.TEAMX_RUNNING_INPUT_TEST_BINARY??''),'Set absolute TEAMX_RUNNING_INPUT_TEST_BINARY');
assert.ok(!real||mode!=='upgrade','Upgrade uses a controlled model');
if(real)assert.ok(path.isAbsolute(process.env.TEAMX_INPUT_COMPARISON_CONFIG??''),'Set absolute TEAMX_INPUT_COMPARISON_CONFIG; credentials use existing model storage');
const output=path.resolve(destination),driver=output+'.driver';
assert.ok(!fs.existsSync(output),'Evidence directory must be new');
fs.mkdirSync(driver,{mode:0o700});
const release=process.env.TEAMX_RUNNING_INPUT_RELEASE;
if(mode==='delivery')assert.ok(path.isAbsolute(release??''),'Set TEAMX_RUNNING_INPUT_RELEASE to an extracted final archive');
const require=createRequire(release?path.join(release,'runtime/dsh/package.json'):import.meta.url);
const pkgPath=require.resolve('@deepseek-ai/dsh/package.json');
const pkg=JSON.parse(fs.readFileSync(pkgPath));
assert.equal(pkg.version,JSON.parse(fs.readFileSync(path.join(here, 'package.json'))).dependencies['@deepseek-ai/dsh']);
assert.ok(require('semver').satisfies(process.version,pkg.engines.node),`DSH requires Node ${pkg.engines.node}`);
const entry=path.join(path.dirname(pkgPath),pkg.bin.dsh);
const env={...process.env,TEAMX_RUNNING_INPUT_SERVICE:'1',TEAMX_RUNNING_INPUT_REAL_MODEL:real?'1':'0',TEAMX_RUNNING_INPUT_INBOX_MODE:mode==='cli'?'cli':'mcp',TEAMX_DSH_BINARY_PATH:release?path.join(release,'runtime/node/bin/node'):process.execPath,TEAMX_DSH_BINARY_ARGS:JSON.stringify([entry]),TEAMX_DSH_OUTPUT:output};
const test={group:'TestRunningInputGroupRuntime',cli:'TestRunningInputServiceRuntime',upgrade:'TestRunningInputUpgradeRuntime',service:'TestRunningInputServiceRuntime',delivery:'TestRunningInputDeliveryRuntime'}[mode];
const selectedCase=process.env.TEAMX_RUNNING_INPUT_CASE;
if(selectedCase)assert.ok(/^[a-z-]+$/.test(selectedCase),'Invalid acceptance case');
const args=['test',...(compileOnly?['-c','-o',process.env.TEAMX_RUNNING_INPUT_TEST_BINARY]:[]),'-tags=e2e','./internal/room','-run',`^${test}$${selectedCase?'/^'+selectedCase+'$':''}`,'-count=1','-v','-timeout=8m'];
const hash=filename=>createHash('sha256').update(fs.readFileSync(filename)).digest('hex');
const manifest={mode,real_model:real,node:process.version,dsh_version:pkg.version,dsh_entry_sha256:hash(entry),node_sha256:hash(process.execPath),npm_lock_sha256:hash(release?path.join(release,'runtime/dsh/package-lock.json'):path.join(here,'package-lock.json')),go_args:args};
fs.writeFileSync(path.join(driver,'manifest.json'),JSON.stringify(manifest,null,2)+'\n');
const log=fs.openSync(path.join(driver,'test.log'),'wx',0o600);
let result;
try { result=spawnSync('go',args,{cwd:root,env,stdio:['ignore',log,log],timeout:510_000}); } finally { fs.closeSync(log); }
assert.equal(result.status,0,`Acceptance failed; inspect ${driver}/test.log`);
if(!compileOnly)assert.equal(JSON.parse(fs.readFileSync(path.join(output,'report.json'))).status,'passed');
console.log(JSON.stringify({status:compileOnly?'compiled':'passed',report:path.join(output,'report.json'),driver}));
