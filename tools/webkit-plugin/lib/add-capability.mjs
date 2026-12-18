// `webkit-plugin add capability <name...> [--plugin <id>] [--profile <ref>]` (plan v2 §7.1): declares a bundle,
// core_read view or named capability in plugin.yaml (a minimal text edit: comments and layout stay), re-validates,
// runs sync and prints the capability diff and whether it needs a re-approval. It never approves anything: the new
// set goes through the same CODEOWNERS review and admin approval as a hand edit.
import fs from 'node:fs';
import path from 'node:path';
import { yaml } from './util.mjs';
import { loadCapabilityCatalog, useError, profileRefs } from './profiles.mjs';
import { approvalHash, explainChanges, formatChanges } from './capabilities.mjs';
import { editManifest } from './manifest-edit.mjs';
import { resolvePluginId, loadTarget, snapshotEntry, gitSnapshot } from './target.mjs';
import { resolveProfile } from './new.mjs';
import { suggest } from './discover.mjs';
import { problem } from './problems.mjs';
import { sync } from './sync.mjs';
import { CAPS_FILE } from './gen.mjs';

/** Capability fields `add capability <field>:<value>` appends to (lists of names the manifest rules check). */
export const LIST_FIELDS = ['audit_actions', 'events_publish', 'events_subscribe', 'jobs', 'permissions', 'resources', 'settings', 'datasets', 'datasets_read', 'saved_filters', 'slots', 'csv_exports', 'integrations'];

/** The manifest edits for one name, or a coded error saying what to write instead. */
export function editsFor(name, p, { profile = '' } = {}, cat = loadCapabilityCatalog()) {
  const caps = (field, value) => ({ op: 'append', path: ['capabilities', field], value, hint: `add "${value}" to capabilities.${field} in plugins/${p.id}/plugin.yaml` });
  if (cat.bundles[name]) {
    const offering = profileRefs(cat).filter((r) => cat.profiles[r].bundles[name]);
    const explicit = Object.values(cat.profiles[offering[0]].bundles[name].core_read || []);
    const explicitHint = explicit.length ? `, or without a profile: webkit-plugin add capability ${explicit.join(' ')}` : '';
    let ref = p.declared?.profile || '';
    const edits = [];
    if (!ref) {
      if (!profile) {
        throw problem('WEBKIT-CAP-003', `"${name}" is a bundle of capabilities.use, which needs profile: <id>@<version>; plugin ${p.id} has no profile`, {
          hint: `webkit-plugin add capability ${name} --profile ${offering[0]}${explicitHint}`,
        });
      }
      ref = resolveProfile(profile, p.manifest.isolation || 'isolated');
      edits.push({ op: 'set', path: ['profile'], value: ref, after: 'tier', hint: `add "profile: ${ref}" to plugins/${p.id}/plugin.yaml` });
    } else if (profile && resolveProfile(profile, p.manifest.isolation || 'isolated') !== ref) {
      throw problem('WEBKIT-CLI-003', `plugin ${p.id} already has profile ${ref}; --profile ${profile} would change it`, {
        hint: `change profile: in plugins/${p.id}/plugin.yaml by hand (a new profile is reviewed like any capability change)`,
      });
    }
    const e = useError(ref, name, cat);
    if (e) throw problem('WEBKIT-CAP-004', e, { hint: `profiles offering it: ${offering.join(', ')}${explicitHint}` });
    edits.push(caps('use', name));
    return edits;
  }
  if (cat.unsupported[name]) throw problem('WEBKIT-CAP-002', `"${name}" is not a bundle: ${cat.unsupported[name]}`, { hint: `edit plugins/${p.id}/plugin.yaml` });
  const view = name.startsWith('core_read:') ? name.slice('core_read:'.length) : name;
  if (cat.core_read[view]) return [caps('core_read', view)];
  if (cat.functions?.[name]?.capability.startsWith('core_read:')) return [caps('core_read', cat.functions[name].capability.slice('core_read:'.length))];
  if (name === 'notify') return [{ op: 'set', path: ['capabilities', 'notify'], value: true, hint: `set "notify: true" under capabilities in plugins/${p.id}/plugin.yaml` }];
  const m = /^([a-z_]+):(.+)$/.exec(name);
  if (m && LIST_FIELDS.includes(m[1])) return [caps(m[1], m[2])];
  throw problem('WEBKIT-CAP-001', `"${name}" is not a bundle, core_read view or <field>:<value> (fields: ${LIST_FIELDS.join(', ')}; notify)`, {
    hint: suggest(cat, name) || 'webkit-plugin capabilities list',
  });
}

function writeAtomic(file, text) {
  const tmp = path.join(path.dirname(file), `.${path.basename(file)}.${process.pid}.tmp`);
  fs.writeFileSync(tmp, text);
  fs.renameSync(tmp, file);
}

export function addCapability(root, names, { plugin, profile, genApi = true, base = 'HEAD', log = console } = {}) {
  const id = resolvePluginId(root, plugin);
  const { p } = loadTarget(root, id);
  if (p.errors.length) {
    throw problem('WEBKIT-MANIFEST-001', `plugins/${id}/plugin.yaml is invalid, fix it first:\n- ${p.errors.join('\n- ')}`, { hint: `webkit-plugin doctor ${id}` });
  }
  const Y = yaml(root);
  const file = path.join(p.dir, 'plugin.yaml');
  const raw = fs.readFileSync(file, 'utf8');
  const edits = [];
  for (const n of names) {
    for (const e of editsFor(n, p, { profile })) {
      if (!edits.some((x) => x.op === e.op && x.path.join('.') === e.path.join('.') && x.value === e.value)) edits.push(e);
    }
  }
  const text = editManifest(Y, raw, edits);
  if (text === raw) {
    log.log(`plugins/${id}/plugin.yaml: ${names.join(', ')} already declared; nothing to change`);
    return { changed: false };
  }
  const before = snapshotEntry(p);
  writeAtomic(file, text);
  const after = loadTarget(root, id).p;
  if (after.errors.length) {
    writeAtomic(file, raw); // never leave a manifest the server would refuse
    throw problem('WEBKIT-MANIFEST-001', `the change was refused, plugins/${id}/plugin.yaml is unchanged:\n- ${after.errors.join('\n- ')}`);
  }
  const entry = snapshotEntry(after);
  log.log(`plugins/${id}/plugin.yaml: ${edits.map((e) => (e.op === 'append' ? `+ ${e.path.slice(1).join('.')}: ${e.value}` : `${e.path.join('.')}: ${e.value}`)).join(', ')}`);
  const changes = explainChanges({ plugins: { [id]: before } }, { plugins: { [id]: entry } });
  log.log(changes.length ? `effective capabilities:\n  ${formatChanges(changes).join('\n  ')}` : 'effective capabilities: unchanged (approval hash unchanged, no re-approval)');
  const git = gitSnapshot(root, base);
  const approved = git.doc?.plugins?.[id];
  if (!approved) log.log(`approval: plugin ${id} is not in the reviewed snapshot (${base}): it needs approval when merged and deployed`);
  else if (approvalHash(approved, id) === approvalHash(entry, id)) log.log(`approval: same approval hash as ${base}: no re-approval`);
  else log.log(`approval: differs from ${base}: re-approval needed (CODEOWNERS review of ${CAPS_FILE}; admins re-approve after deploy)`);
  // the diff of plugins.capabilities.json that sync prints is the one above
  const quiet = { log: (m) => (String(m).startsWith(`${CAPS_FILE}:`) ? undefined : log.log(m)), warn: (m) => log.warn(m) };
  sync(root, { genApi, log: quiet });
  return { changed: true, changes };
}
