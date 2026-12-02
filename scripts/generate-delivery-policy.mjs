import * as fs from 'node:fs';
import * as p from 'node:path';
import { fileURLToPath } from 'node:url';
import { readDeliveryPolicy, readProfileLock } from './package-profiles.mjs';

// Runtime consumers embed only the static projection, never build machinery or
// download locks. Keep ownership and supply rules at their existing sources.
export function generatedDeliveryPolicy() {
  return JSON.stringify({ ...readDeliveryPolicy(), profiles: Object.fromEntries(
    Object.entries(readProfileLock().profiles).map(([name, entry]) => [name, entry.required_dependencies])) }, null, 2) + '\n';
}
const file = p.resolve(p.dirname(fileURLToPath(import.meta.url)), '../internal/delivery/policy.json');
export function checkGeneratedDeliveryPolicy() {
  if (fs.readFileSync(file, 'utf8') !== generatedDeliveryPolicy()) throw Error('Delivery policy drift: run node scripts/generate-delivery-policy.mjs');
}
if (process.argv[1] === fileURLToPath(import.meta.url)) {
  if (process.argv.includes('--check')) checkGeneratedDeliveryPolicy();
  else fs.writeFileSync(file, generatedDeliveryPolicy());
}
