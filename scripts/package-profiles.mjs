import * as p from 'node:path';
import { fileURLToPath } from 'node:url';
import { hash, json, must } from './package-lib.mjs';

const root = p.resolve(p.dirname(fileURLToPath(import.meta.url)), '..');
export const serviceProfiles = ['standard', 'opencsg'];
export const profileNames = ['core', 'standard', 'opencsg', 'full'];
const autoRouting = 'opencsg-auto';
const routingPrefix = 'github.com/go-aie/teamx/builtin/modelrouting/';
const autoEntry = routingPrefix + 'opencsg';
export const readProfileLock = () => json(p.join(root, 'packaging/dependencies.lock.json'));
export const deliveryPolicyPath = 'build/recipe/platform-delivery.json';
export function readDeliveryPolicy(sourceRoot = root) {
 return validateDeliveryPolicy(json(p.join(sourceRoot, deliveryPolicyPath)));
}
export function validateDeliveryPolicy(policy) {
 must([1,2].includes(policy.schema_version), 'Unknown platform delivery schema');
 const defaults = policy.schema_version === 1 ? Object.keys(policy.platforms).sort() : policy.default_platforms;
 must(Array.isArray(defaults) && new Set(defaults).size === defaults.length &&
  JSON.stringify(defaults) === JSON.stringify([...defaults].sort()) && defaults.every(name=>Object.hasOwn(policy.platforms,name)), 'Invalid default platforms');
 if (Object.hasOwn(policy, 'product_defaults')) {
  must(policy.schema_version === 2 && policy.product_defaults && typeof policy.product_defaults === 'object' &&
   !Array.isArray(policy.product_defaults) && JSON.stringify(Object.keys(policy.product_defaults).sort()) === JSON.stringify([...profileNames].sort()), 'Invalid product defaults');
  for (const entry of Object.values(policy.product_defaults)) {
   must(entry && Object.keys(entry).every(key => ['platforms', 'resource_variant', 'model_routing'].includes(key)) &&
    (!Object.hasOwn(entry, 'model_routing') || ['', autoRouting].includes(entry.model_routing)) &&
    Array.isArray(entry.platforms) && new Set(entry.platforms).size === entry.platforms.length &&
    JSON.stringify(entry.platforms) === JSON.stringify([...entry.platforms].sort()) &&
    entry.platforms.every(name => Object.hasOwn(policy.platforms, name)) &&
    ['legacy-full/v1', 'selected/v1'].includes(entry.resource_variant), 'Invalid product default selection');
  }
 }
 return {...policy, default_platforms: defaults};
}

// Static ownership is shared with the Go helper plan. The dependency lock owns
// profile supply, versions and sources; composition owns the selected platforms.
export function deliveryPlan(profile, composition, lock = readProfileLock()) {
  const policy = readDeliveryPolicy();
  must([1,2].includes(policy.schema_version), 'Unknown platform delivery schema');
  const names = Object.keys(policy.platforms).sort();
  const selected = composition === undefined ? policy.default_platforms : composition.platforms;
  must(composition === undefined || composition.schema_version === 1, 'Unknown composition schema');
  must(Array.isArray(selected) && new Set(selected).size === selected.length &&
    selected.every(name => names.includes(name)), 'Invalid delivery platforms');
  const platforms = [...selected].sort();
  const all = Object.values(policy.platforms).map(entry => entry.dependency).filter(Boolean);
  const required = platforms.map(name => policy.platforms[name].dependency).filter(Boolean);
  const supplied = profileDependencies(profile, lock);
  const bundled = supplied.filter(name => !all.includes(name) || required.includes(name));
  must(bundled.every(name => lock.dependencies[name]), 'Unknown delivery dependency');
  return {
    schema_version: 1, profile, platforms,
    bundled_dependencies: bundled,
    host_dependencies: required.filter(name => !bundled.includes(name)),
    programs: platforms.flatMap(name => policy.platforms[name].programs)
  };
}

export function profileDependencies(profile, lock = readProfileLock()) {
  must(profileNames.includes(profile) && lock.profiles?.[profile], `Unknown profile: ${profile}`);
  return lock.profiles[profile].required_dependencies;
}

export function hasDependency(profile, dependency, lock, composition) {
  return deliveryPlan(profile, composition, lock).bundled_dependencies.includes(dependency);
}

export function checkManifestProfile(manifest, lock = readProfileLock()) {
  if (Object.hasOwn(manifest, 'composition')) validateComposition(manifest.composition);
  else must(!manifest.delivery && !manifest.build, 'Build/delivery requires composition');
  const plan = deliveryPlan(manifest.profile, manifest.composition, lock);
  const expected = [...plan.bundled_dependencies].sort();
  must(JSON.stringify(Object.keys(manifest.dependencies || {}).sort()) === JSON.stringify(expected),
    'Manifest dependencies differ from profile');
  if (manifest.build?.packaging_contract === 'delivery/v1') must(manifest.delivery, 'Missing delivery projection');
  if (manifest.delivery) must(JSON.stringify(manifest.delivery) === JSON.stringify(plan), 'Manifest delivery projection mismatch');
}

export function releaseProfiles(lock) {
  const profiles = lock.release?.profiles;
  must(Array.isArray(profiles) && new Set(profiles).size === profiles.length &&
    ['core', 'standard'].every(name => profiles.includes(name)) &&
    profiles.every(name => profileNames.includes(name) && lock.profiles[name]), 'Incomplete or unknown release profiles');
  must(profiles.includes(lock.release.recommended_profile), 'Recommended profile is outside release scope');
  return profiles;
}

// Identity is the recipe's version-independent upgrade boundary. Keep the wire
// field order aligned with build/recipe.Composition's identity struct.
export function validateComposition(c) {
  must(c?.schema_version === 1 && c.fixed_base === 'file-dsh/v1' && ['legacy-full/v1', 'selected/v1'].includes(c.resource_variant), 'Unknown composition description');
  deliveryPlan('core', c);
  for (const values of [c.platforms, c.entries]) must(Array.isArray(values) &&
    values.every(value => typeof value === 'string') && new Set(values).size === values.length &&
    JSON.stringify([...values].sort()) === JSON.stringify(values), 'Composition must be normalized');
  const prefix = 'github.com/go-aie/teamx/builtin/platforms/';
  must(c.platforms.every(name => c.entries.includes(prefix + name)) &&
    c.entries.every(entry => entry && !/[\\\s]/.test(entry) && (!entry.startsWith(prefix) || c.platforms.includes(entry.slice(prefix.length)))), 'Composition entry/platform mismatch');
  must(c.entries.every(entry => !entry.startsWith(routingPrefix) || entry === autoEntry), 'Unknown model routing entry');
  must(c.id === hash(JSON.stringify({ schema_version: c.schema_version, entries: c.entries, fixed_base: c.fixed_base, resource_variant: c.resource_variant })), 'Composition identity mismatch');
  const names = readDeliveryPolicy().default_platforms;
  must(c.default === (JSON.stringify(c.platforms) === JSON.stringify(names) && c.entries.length === names.length), 'Composition default mismatch');
}

// Only implicit product builds use these defaults. Old manifests and explicit
// recipes without platforms retain default_platforms and legacy resources.
export function productSelection(profile, policy = readDeliveryPolicy()) {
  must(profileNames.includes(profile), 'Invalid product profile');
  return structuredClone(policy.product_defaults?.[profile] ??
    { platforms: policy.default_platforms, resource_variant: 'legacy-full/v1' });
}
export function historicalComposition() {
  return productComposition('standard', { ...readDeliveryPolicy(), product_defaults: undefined });
}
export function productComposition(profile, policy = readDeliveryPolicy()) {
  const selected = productSelection(profile, policy);
  const entries = selected.platforms.map(name => 'github.com/go-aie/teamx/builtin/platforms/' + name);
  if (selected.model_routing) {
    must(selected.model_routing === autoRouting, 'Unknown model routing selection');
    entries.push(autoEntry);
    entries.sort();
  }
  const identity = { schema_version: 1, entries, fixed_base: 'file-dsh/v1', resource_variant: selected.resource_variant };
  return { ...identity, platforms: selected.platforms,
    default: entries.length === selected.platforms.length && JSON.stringify(selected.platforms) === JSON.stringify(policy.default_platforms), id: hash(JSON.stringify(identity)) };
}
// Check the normalized recipe as well as the actual declarations. An external
// tool with the same name cannot stand in for the built-in routing package.
export function extensionNames(recipe) {
  const { composition, model_routing: routing = '', tools = [] } = recipe;
  must(['', autoRouting].includes(routing) && composition.entries.includes(autoEntry) === Boolean(routing),
    'Build model routing differs from composition');
  const names = [...composition.platforms, ...tools.map(tool => tool.name)];
  if (routing) names.push(routing);
  must(new Set(names).size === names.length, 'Duplicate extension name');
  return names.sort();
}

export function isProductDefault(profile, composition) {
  validateComposition(composition);
  return composition.id === productComposition(profile).id;
}

// Default assets keep the established channel names. Custom deliveries share
// the service release identity, including the full stable composition digest.
export function packageName(version, target, profile, composition) {
  if (composition !== undefined) validateComposition(composition);
  must(/^[A-Za-z0-9][A-Za-z0-9._-]{0,150}$/.test(version), 'Invalid package version');
  must(/^(darwin|linux)-(amd64|arm64)$/.test(target), 'Invalid package target');
  must(profileNames.includes(profile), 'Invalid package profile');
  return `teamx-${version}-${target}-${profile}${composition && !isProductDefault(profile, composition) ? '-' + composition.id : ''}`;
}
