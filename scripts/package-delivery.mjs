import * as fs from 'node:fs';
import * as p from 'node:path';
import { hash, inventory, inventorySubset, json, must } from './package-lib.mjs';
import { deliveryPlan, readProfileLock } from './package-profiles.mjs';

export function checkAcceptedDelivery(accepted, lock = readProfileLock()) {
  const plan = deliveryPlan(accepted.link.profile, accepted.link.composition, lock);
  must(JSON.stringify(accepted.programs) === JSON.stringify(plan.programs), 'Build helper plan differs from delivery selection');
  return plan;
}

export function deliveryAssets(assets, plan) {
  return assets.files.filter(asset => (!asset.platform || plan.platforms.includes(asset.platform)) &&
    (!asset.dependency || plan.bundled_dependencies.includes(asset.dependency)));
}

// Manifest records describe the supplied closure, never host installations.
export function dependencyRecords({ root, bundle, target, plan, lock, items = inventory(bundle) }) {
  return Object.fromEntries(plan.bundled_dependencies.map(name => {
    const entry = lock.dependencies[name];
    const runtime = name === 'lark-cli' ? 'lark' : name;
    return [name, {
      ...entry,
      ...(['glab', 'scn'].includes(name) ? { artifact: json(p.join(root, entry.contract)).platforms[target.replace('-', '_')] } : {}),
      runtime_sha256: hash(JSON.stringify(inventorySubset(bundle, items, `runtime/${runtime}`)))
    }];
  }));
}

// Cache verification and candidate checks use actual files as well as the plan.
// Check every known platform-owned root so a cache cannot smuggle another CLI.
export function checkDependencySupply(directory, plan) {
  const paths = {
    node: ['runtime/node'], dsh: ['runtime/dsh', 'THIRD_PARTY_NOTICES/dsh-dependencies.json'],
    glab: ['runtime/glab', 'bin/glab'], 'lark-cli': ['runtime/lark', 'bin/lark-cli'],
    scn: ['runtime/scn', 'bin/scn'],
    git: ['runtime/git', 'bin/git', 'THIRD_PARTY_NOTICES/git-source', 'THIRD_PARTY_NOTICES/git-materials.json']
  };
  for (const [name, owned] of Object.entries(paths)) for (const file of owned) {
    const present = fs.existsSync(p.join(directory, file));
    must(present === plan.bundled_dependencies.includes(name), `Dependency supply mismatch: ${file}`);
  }
}
