import * as p from 'node:path';
import { fileURLToPath } from 'node:url';
import { hash, json, must } from './package-lib.mjs';

const root = p.resolve(p.dirname(fileURLToPath(import.meta.url)), '..');
const platformPrefix = 'github.com/go-aie/teamx/builtin/platforms/';
const applicationPrefix = 'github.com/go-aie/teamx/builtin/application/';
const applicationPath = id => applicationPrefix + id.slice('teamx/'.length);
const routingPrefix = 'github.com/go-aie/teamx/builtin/modelrouting/';
const validName = name => typeof name === 'string' && /^[a-z][a-z0-9-]*$/.test(name);
const unique = values => Array.isArray(values) && new Set(values).size === values.length;
const normalized = values => unique(values) && values.every((v, i) => typeof v === 'string' && (!i || v > values[i-1]));
export const readProfileLock = (sourceRoot = root) => json(p.join(sourceRoot, 'packaging/dependencies.lock.json'));
export const deliveryPolicyPath = 'build/recipe/platform-delivery.json';
export function readDeliveryPolicy(sourceRoot = root, lock = readProfileLock(sourceRoot)) {
  return validateDeliveryPolicy(json(p.join(sourceRoot, deliveryPolicyPath)), lock);
}

function applicationPlugins(ids, entries) {
  must(unique(ids) && ids.every(id => typeof id === 'string' && Object.hasOwn(entries, id)),
    'Invalid or duplicate application_plugins');
  for (const id of ids) if (id.startsWith('teamx/model-gateway/'))
    must(ids.includes(id.replace('/model-gateway/', '/auth/')), 'Application gateway requires matching login');
  return [...ids].sort();
}

export function validateDeliveryPolicy(policy, lock = readProfileLock()) {
  const version = policy.schema_version;
  must([1, 2, 3].includes(version), 'Unknown platform delivery schema');
  const defaults = version === 1 ? Object.keys(policy.platforms).sort() : policy.default_platforms;
  const validPlatforms = list => normalized(list) && list.every(name => Object.hasOwn(policy.platforms, name));
  must(validPlatforms(defaults), 'Invalid default platforms');
  // Older snapshots fixed the routing implementation in code. Only the entry
  // mapping is shared with them. Selections always come from the snapshot.
  const routes = version < 3 ? json(p.join(root, deliveryPolicyPath)).model_routing_entries : policy.model_routing_entries;
  must(routes && typeof routes === 'object' && !Array.isArray(routes) && unique(Object.values(routes)) &&
    Object.entries(routes).every(([id, path]) => validName(id) && !Object.hasOwn(policy.platforms, id) &&
      typeof path === 'string' && path.startsWith(routingPrefix) && validName(path.slice(routingPrefix.length))), 'Invalid model routing entries');
  const apps = policy.application_plugin_entries === undefined ? {} : policy.application_plugin_entries;
  must(apps && typeof apps === 'object' && !Array.isArray(apps) && unique(Object.values(apps)) &&
    Object.entries(apps).every(([id, name]) => /^teamx\/(auth|model-gateway)\/[a-z][a-z0-9-]*$/.test(id) &&
      name === id.slice('teamx/'.length).replace('/', '-') && !Object.hasOwn(policy.platforms, name) &&
      !Object.hasOwn(routes, name)), 'Invalid application plugin entries');
  const products = policy.product_defaults;
  const legacy = version < 3 && !Object.hasOwn(policy, 'product_defaults');
  must(legacy || (version !== 1 && products && typeof products === 'object' &&
    !Array.isArray(products) && Object.keys(products).length > 0), 'Invalid product defaults');
  const entries = legacy ? Object.keys(lock.profiles).map(name => [name, { platforms: defaults, resource_variant: 'legacy-full/v1' }])
    : Object.entries(products);
  const fields = ['platforms', 'resource_variant', 'model_routing'];
  if (version === 3) fields.push('supply', 'service_targets', 'application_plugins');
  const resolved = {};
  for (const [name, entry] of entries) {
    must(validName(name) && entry && Object.keys(entry).every(key => fields.includes(key)) &&
      (!Object.hasOwn(entry, 'model_routing') || entry.model_routing === '' ||
        typeof entry.model_routing === 'string' && Object.hasOwn(routes, entry.model_routing)) &&
      validPlatforms(entry.platforms) && ['legacy-full/v1', 'selected/v1'].includes(entry.resource_variant),
    'Invalid product default selection: ' + name);
    const supply = version < 3 ? name : entry.supply;
    const targets = version < 3 ? (['standard', 'opencsg'].includes(name) ? Object.keys(lock.targets) : []) : entry.service_targets;
    must(validName(supply) && Object.hasOwn(lock.profiles, supply), 'Unknown product supply: ' + name);
    const deps = lock.profiles[supply].required_dependencies;
    must(unique(deps) && deps.includes('node') && deps.includes('dsh') &&
      deps.every(dep => typeof dep === 'string' && Object.hasOwn(lock.dependencies, dep)), 'Invalid product dependencies: ' + name);
    must(unique(targets) && targets.every(target => typeof target === 'string' && Object.hasOwn(lock.targets, target)),
      'Invalid product service targets: ' + name);
    resolved[name] = { ...entry, supply, service_targets: targets };
    if (Object.hasOwn(entry, 'application_plugins'))
      resolved[name].application_plugins = applicationPlugins(entry.application_plugins, apps);
  }
  return { ...policy, application_plugin_entries: apps, default_platforms: defaults, model_routing_entries: routes, product_defaults: resolved };
}

export function serviceTarget(profile, target, policy = readDeliveryPolicy()) {
  return validName(profile) && Object.hasOwn(policy.product_defaults, profile) && policy.product_defaults[profile].service_targets.includes(target);
}

export function serviceArchive(manifest, policy = readDeliveryPolicy()) {
  return serviceTarget(manifest.profile, manifest.target, policy) &&
    (manifest.composition != null || manifest.profile === 'standard' && !Object.hasOwn(manifest, 'composition'));
}

// Supply and selection are independent. Helpers always follow the platforms.
export function deliveryPlan(profile, composition, lock = readProfileLock(), policy = readDeliveryPolicy(root, lock)) {
  const selected = composition === undefined ? policy.default_platforms : composition.platforms;
  if (composition?.schema_version === 2) validateComposition(composition, policy);
  else must(composition === undefined || composition.schema_version === 1 && !Object.hasOwn(composition, 'application_plugins'), 'Unknown composition schema');
  must(unique(selected) && selected.every(name => Object.hasOwn(policy.platforms, name)), 'Invalid delivery platforms');
  const platforms = [...selected].sort();
  const all = Object.values(policy.platforms).map(entry => entry.dependency).filter(Boolean);
  const required = platforms.map(name => policy.platforms[name].dependency).filter(Boolean);
  const supplied = profileDependencies(profile, lock, policy);
  const bundled = supplied.filter(name => !all.includes(name) || required.includes(name));
  return {
    schema_version: 1, profile, platforms,
    bundled_dependencies: bundled,
    host_dependencies: required.filter(name => !bundled.includes(name)),
    programs: platforms.flatMap(name => policy.platforms[name].programs)
  };
}

export function profileDependencies(profile, lock = readProfileLock(), policy = readDeliveryPolicy(root, lock)) {
  must(validName(profile) && Object.hasOwn(policy.product_defaults, profile), `Unknown profile: ${profile}`);
  const { supply } = policy.product_defaults[profile];
  must(Object.hasOwn(lock.profiles, supply), 'Unknown product supply: ' + profile);
  return lock.profiles[supply].required_dependencies;
}

export function hasDependency(profile, dependency, lock, composition, policy) {
  return deliveryPlan(profile, composition, lock, policy).bundled_dependencies.includes(dependency);
}

export function checkManifestProfile(manifest, lock = readProfileLock(), policy = readDeliveryPolicy(root, lock)) {
  if (Object.hasOwn(manifest, 'composition')) validateComposition(manifest.composition, policy);
  else {
    must(!Object.hasOwn(manifest, 'delivery') && !Object.hasOwn(manifest, 'build'), 'Build/delivery requires composition');
    must(['core', 'standard', 'full'].includes(manifest.profile), 'Missing product composition');
  }
  const plan = deliveryPlan(manifest.profile, manifest.composition, lock, policy);
  const expected = [...plan.bundled_dependencies].sort();
  must(JSON.stringify(Object.keys(manifest.dependencies || {}).sort()) === JSON.stringify(expected),
    'Manifest dependencies differ from profile');
  if (manifest.build?.packaging_contract === 'delivery/v1') must(manifest.delivery, 'Missing delivery projection');
  if (Object.hasOwn(manifest, 'delivery')) must(JSON.stringify(manifest.delivery) === JSON.stringify(plan), 'Manifest delivery projection mismatch');
}

export function releaseProfiles(lock, policy = readDeliveryPolicy(root, lock)) {
  const profiles = lock.release?.profiles;
  must(unique(profiles) && ['core', 'standard'].every(name => profiles.includes(name)) &&
    profiles.every(name => validName(name) && Object.hasOwn(policy.product_defaults, name)), 'Incomplete or unknown release profiles');
  must(profiles.includes(lock.release.recommended_profile), 'Recommended profile is outside release scope');
  return profiles;
}

// Identity is the recipe's version-independent upgrade boundary. Keep the wire
// field order aligned with build/recipe.Composition's identity struct.
export function validateComposition(c, policy = readDeliveryPolicy()) {
  must([1, 2].includes(c?.schema_version) && (c.schema_version === 2) === Object.hasOwn(c, 'application_plugins') && c.fixed_base === 'file-dsh/v1' && ['legacy-full/v1', 'selected/v1'].includes(c.resource_variant), 'Unknown composition description');
  must(normalized(c.platforms) && normalized(c.entries), 'Composition must be normalized');
  must(c.platforms.every(name => Object.hasOwn(policy.platforms, name) && c.entries.includes(platformPrefix + name)) &&
    c.entries.every(entry => entry && !/[\\\s]/.test(entry) && (!entry.startsWith(platformPrefix) || c.platforms.includes(entry.slice(platformPrefix.length)))), 'Composition entry/platform mismatch');
  const routed = c.entries.filter(entry => entry.startsWith(routingPrefix));
  must(routed.length <= 1 && routed.every(entry => Object.values(policy.model_routing_entries).includes(entry)), 'Unknown model routing entry');
  const plugins = c.schema_version === 2 ? applicationPlugins(c.application_plugins, policy.application_plugin_entries) : [];
  must(normalized(c.application_plugins ?? []) && JSON.stringify(c.entries.filter(path => path.startsWith(applicationPrefix))) ===
    JSON.stringify(plugins.map(applicationPath)), 'Composition application plugin entry mismatch');
  must(c.id === hash(JSON.stringify(identityOf(c))), 'Composition identity mismatch');
  const names = policy.default_platforms;
  must(c.default === (c.schema_version === 1 && JSON.stringify(c.platforms) === JSON.stringify(names) && c.entries.length === names.length), 'Composition default mismatch');
}

// Only recipe fields cross the independent builder boundary.
export function productSelection(profile, policy = readDeliveryPolicy()) {
  must(validName(profile) && Object.hasOwn(policy.product_defaults, profile), 'Invalid product profile');
  const { platforms, resource_variant, model_routing, application_plugins } = policy.product_defaults[profile];
  return { platforms: [...platforms], resource_variant, ...(model_routing ? { model_routing } : {}),
    ...(application_plugins !== undefined ? { application_plugins: [...application_plugins] } : {}) };
}
export function historicalComposition(policy = readDeliveryPolicy()) {
  return compositionFor({ platforms: [...policy.default_platforms], resource_variant: 'legacy-full/v1' }, policy);
}
export function productComposition(profile, policy = readDeliveryPolicy()) {
  return compositionFor(productSelection(profile, policy), policy);
}
function identityOf({ entries, fixed_base, resource_variant, application_plugins }) {
  if (application_plugins === undefined) return { schema_version: 1, entries, fixed_base, resource_variant };
  return { schema_version: 2, entries, fixed_base, resource_variant, application_plugins };
}
function compositionFor(selected, policy) {
  const entries = selected.platforms.map(name => platformPrefix + name);
  if (selected.model_routing) entries.push(policy.model_routing_entries[selected.model_routing]);
  if (selected.application_plugins) entries.push(...selected.application_plugins.map(applicationPath));
  const identity = identityOf({ ...selected, entries: entries.sort(), fixed_base: 'file-dsh/v1' });
  return { ...identity, platforms: selected.platforms,
    default: identity.schema_version === 1 && entries.length === selected.platforms.length && JSON.stringify(selected.platforms) === JSON.stringify(policy.default_platforms), id: hash(JSON.stringify(identity)) };
}
// An external tool with the same name cannot stand in for a built-in route.
export function extensionNames(recipe, policy = readDeliveryPolicy()) {
  const { composition, model_routing: routing = '', tools = [] } = recipe;
  const entries = composition.entries.filter(entry => entry.startsWith(routingPrefix));
  must(routing === '' ? !entries.length : typeof routing === 'string' && Object.hasOwn(policy.model_routing_entries, routing) &&
    entries.length === 1 && entries[0] === policy.model_routing_entries[routing], 'Build model routing differs from composition');
  const names = [...composition.platforms, ...tools.map(tool => tool.name)];
  if (routing) names.push(routing);
  const apps = policy.application_plugin_entries;
  must(!tools.some(tool => Object.values(apps).includes(tool.name)), 'Reserved application extension name');
  if (composition.schema_version === 2) {
    validateComposition(composition, policy);
    names.push(...composition.application_plugins.map(id => apps[id]));
  }
  must(new Set(names).size === names.length, 'Duplicate extension name');
  return names.sort();
}

export function isProductDefault(profile, composition, policy = readDeliveryPolicy()) {
  validateComposition(composition, policy);
  return composition.id === productComposition(profile, policy).id;
}

export function packageName(version, target, profile, composition, policy = readDeliveryPolicy()) {
  must(/^[A-Za-z0-9][A-Za-z0-9._-]{0,150}$/.test(version), 'Invalid package version');
  must(/^(darwin|linux)-(amd64|arm64)$/.test(target), 'Invalid package target');
  must(validName(profile) && Object.hasOwn(policy.product_defaults, profile), 'Invalid package profile');
  if (composition !== undefined && !isProductDefault(profile, composition, policy))
    return `teamx-${version}-${target}-${profile}-${composition.id}`;
  return `teamx-${version}-${target}-${profile}`;
}
