import * as fs from 'node:fs';
import * as p from 'node:path';
import { fileURLToPath } from 'node:url';
import { readDeliveryPolicy, readProfileLock } from './package-profiles.mjs';

// The independent Go builder cannot embed files outside build/. Both modules
// need only the locked dependency names, never versions or download sources.
const root = p.resolve(p.dirname(fileURLToPath(import.meta.url)), '..');
function projections() {
  const lock = readProfileLock();
  const policy = readDeliveryPolicy(root, lock);
  const supply = {
    profiles: Object.fromEntries(Object.entries(lock.profiles).map(([name, entry]) => [name, entry.required_dependencies])),
    targets: Object.keys(lock.targets).sort()
  };
  return {
    'build/recipe/supply.json': supply,
    'internal/delivery/policy.json': { ...policy, ...supply }
  };
}
const encode = value => JSON.stringify(value, null, 2) + '\n';
export function generatedDeliveryPolicy() {
  return encode(projections()['internal/delivery/policy.json']);
}
export function checkGeneratedDeliveryPolicy() {
  for (const [path, value] of Object.entries(projections()))
    if (fs.readFileSync(p.join(root, path), 'utf8') !== encode(value))
      throw Error('Delivery policy drift in ' + path + ': run node scripts/generate-delivery-policy.mjs');
}
if (process.argv[1] === fileURLToPath(import.meta.url)) {
  if (process.argv.includes('--check')) checkGeneratedDeliveryPolicy();
  else for (const [path, value] of Object.entries(projections())) fs.writeFileSync(p.join(root, path), encode(value));
}
