import { hash } from '../package-lib.mjs';
// Same serialized recipe contract, independent of the code that validates it.
export function composition(platforms = ['gitlab', 'lark', 'scion'], extra = [], resourceVariant = 'legacy-full/v1') {
  const selected = [...platforms].sort();
  const identity = { schema_version: 1,
    entries: [...selected.map(name => 'github.com/go-aie/teamx/builtin/platforms/' + name), ...extra].sort(),
    fixed_base: 'file-dsh/v1', resource_variant: resourceVariant };
  return { ...identity, platforms: selected, default: selected.join() === 'gitlab,lark,scion' && !extra.length,
    id: hash(JSON.stringify(identity)) };
}
