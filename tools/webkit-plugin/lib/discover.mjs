// `webkit-plugin capabilities list | describe <name>` (plan v2 §7.1, PR-11): what the framework offers a plugin,
// read from capability-catalog.json (generated from contracts/core-api by `make core-api-gen`) and the SDK table.
import { loadCapabilityCatalog, profileRefs } from './profiles.mjs';
import { SDK_CALLS } from './sdk-map.mjs';
import { problem } from './problems.mjs';

const pd = (v) => (v?.length ? v.join(', ') : 'none');
const pad = (s, n) => String(s).padEnd(n);

/** Profiles (ref) offering bundle id. */
const profilesOf = (cat, id) => profileRefs(cat).filter((r) => cat.profiles[r].bundles[id]);

/** Bundle ids whose expansion includes core_read view. */
const bundlesWithView = (cat, view) =>
  Object.keys(cat.bundles)
    .sort()
    .filter((b) => profileRefs(cat).some((r) => cat.profiles[r].bundles[b]?.core_read?.includes(view)));

/** The expansion of a bundle (the same in every profile offering it: corecatalog checks it). */
function expansion(cat, id) {
  const ref = profilesOf(cat, id)[0];
  return ref ? cat.profiles[ref].bundles[id] : null;
}

const expansionText = (g) => [g.core_read?.length ? `core_read: [${g.core_read.join(', ')}]` : '', g.notify ? 'notify: true' : ''].filter(Boolean).join(', ');

/** Plain-text table of everything a manifest can name. */
export function listLines(cat = loadCapabilityCatalog()) {
  const out = ['Profiles (profile: <id>@<version>; a profile grants nothing by itself, it names the bundles of capabilities.use)'];
  for (const r of profileRefs(cat)) out.push(`  ${pad(r, 14)} max ${cat.profiles[r].max_risk}  ${cat.profiles[r].summary}`);
  out.push('', 'Bundles (capabilities.use)');
  for (const id of Object.keys(cat.bundles).sort()) {
    const b = cat.bundles[id];
    out.push(`  ${pad(id, 16)} ${b.risk}  ${pad(expansionText(expansion(cat, id)), 52)} profiles: ${profilesOf(cat, id).join(', ')}`);
    out.push(`  ${pad('', 16)}     ${b.summary}`);
  }
  out.push('', 'core_api views (capabilities.core_read)');
  for (const id of Object.keys(cat.core_read).sort()) {
    const v = cat.core_read[id];
    const via = bundlesWithView(cat, id);
    out.push(`  ${pad(id, 24)} ${v.risk}  ${pad(v.status, 12)} personal data: ${pad(pd(v.personal_data), 18)} ${via.length ? `bundle: ${via.join(', ')}` : 'explicit only'}`);
  }
  out.push('', 'Capabilities checked by a core_api function');
  for (const id of Object.keys(cat.capabilities).sort()) {
    const c = cat.capabilities[id];
    out.push(`  ${pad(id, 24)} ${c.risk}  ${pad(c.status, 12)} core_api.${c.object}`);
  }
  out.push('', 'Not bundles (capabilities.use refuses them; write instead)');
  for (const id of Object.keys(cat.unsupported).sort()) out.push(`  ${pad(id, 24)} ${cat.unsupported[id]}`);
  out.push('', 'Details: webkit-plugin capabilities describe <bundle|view|function|capability|profile>');
  return out;
}

const sdkLines = (ids) => {
  const calls = [...new Set(ids.flatMap((i) => SDK_CALLS[i] || []))];
  return calls.length ? calls.map((c) => `  ${c}`) : ['  (SQL only)'];
};

function viewLines(cat, id) {
  const v = cat.core_read[id];
  const via = bundlesWithView(cat, id);
  const fns = v.functions || [];
  const out = [
    `core_read view ${id}  (core_api.${id})`,
    `  ${v.summary || ''}`.trimEnd(),
    `Risk           ${v.risk}${v.risk >= 'L3' ? ' (never part of a bundle: declared and approved on its own)' : ''}`,
    `Personal data  ${pd(v.personal_data)}`,
    `Status         ${v.status}`,
  ];
  if (v.columns?.length) out.push(`Columns        ${v.columns.join(', ')}`);
  out.push(`Granted by     capabilities.core_read: [${id}]${via.length ? `, or capabilities.use: ${via.join(' / ')}` : ''}`);
  if (fns.length) {
    out.push('Functions      (EXECUTE granted with the view)');
    for (const f of fns) out.push(`  core_api.${f}  ${cat.functions?.[f]?.status || ''}  ${cat.functions?.[f]?.summary || ''}`.trimEnd());
  }
  out.push('SDK', ...sdkLines([id, ...fns]));
  out.push('', `Add it: webkit-plugin add capability ${via.length ? via[0] : id}`);
  return out;
}

function bundleLines(cat, id) {
  const b = cat.bundles[id];
  const g = expansion(cat, id);
  const out = [`bundle ${id}`, `  ${b.summary}`, `Risk           ${b.risk} (highest of what it expands to)`, `Profiles       ${profilesOf(cat, id).join(', ')}`, `Expands to     ${expansionText(g)}`];
  for (const v of g.core_read || []) {
    const o = cat.core_read[v];
    out.push(`  core_read ${pad(v, 22)} ${o.risk}  personal data: ${pd(o.personal_data)}${o.functions?.length ? `  functions: ${o.functions.join(', ')}` : ''}`);
  }
  if (g.notify) out.push(`  notify                         ${cat.capabilities.notify?.risk || ''}  core_api.${cat.capabilities.notify?.object || 'notify_send'}`);
  out.push('SDK', ...sdkLines([...(g.core_read || []).flatMap((v) => [v, ...(cat.core_read[v].functions || [])]), ...(g.notify ? ['notify_send'] : [])]));
  out.push('', `Add it: webkit-plugin add capability ${id}   (needs profile: ${profilesOf(cat, id).join(' or ')})`);
  return out;
}

function functionLines(cat, id) {
  const f = cat.functions[id];
  const view = f.capability.startsWith('core_read:') ? f.capability.slice('core_read:'.length) : '';
  return [
    `core_api function ${id}`,
    `  ${f.summary}`,
    `Capability     ${f.capability}${view ? ` (EXECUTE follows capabilities.core_read: [${view}])` : ''}`,
    `Risk           ${f.risk}`,
    `Personal data  ${pd(f.personal_data)}`,
    `Status         ${f.status}`,
    'SDK',
    ...sdkLines([id]),
    '',
    `Add it: webkit-plugin add capability ${view ? bundlesWithView(cat, view)[0] || view : f.capability}`,
  ];
}

function capabilityLines(cat, id) {
  const c = cat.capabilities[id];
  const valueHint = id === 'notify' ? 'notify: true' : `${id}: [<plugin id>.<name>]`;
  return [
    `capability ${id}`,
    `  ${c.summary || ''}`.trimEnd(),
    `Checked by     core_api.${c.object}`,
    `Risk           ${c.risk}`,
    `Personal data  ${pd(c.personal_data)}`,
    `Status         ${c.status}`,
    `Declared as    capabilities.${valueHint}`,
    'SDK',
    ...sdkLines([c.object]),
    '',
    `Add it: webkit-plugin add capability ${id === 'notify' ? 'notify' : `${id}:<plugin id>.<name>`}`,
  ];
}

function profileLines(cat, ref) {
  const p = cat.profiles[ref];
  const out = [`profile ${ref}`, `  ${p.summary}`, `Max risk       ${p.max_risk}`, 'Bundles'];
  for (const id of Object.keys(p.bundles).sort()) out.push(`  ${pad(id, 16)} ${cat.bundles[id].risk}  ${expansionText(p.bundles[id])}`);
  out.push('', 'A profile grants nothing by itself: name its bundles in capabilities.use. Released versions never change.');
  return out;
}

/** Lines describing name, or a WEBKIT-CAP-001 error with close names. */
export function describeLines(name, cat = loadCapabilityCatalog()) {
  const n = name.startsWith('core_read:') ? name.slice('core_read:'.length) : name;
  if (cat.bundles[n]) return bundleLines(cat, n);
  if (cat.core_read[n]) return viewLines(cat, n);
  if (cat.functions?.[n]) return functionLines(cat, n);
  if (cat.capabilities[n]) return capabilityLines(cat, n);
  if (cat.profiles[n]) return profileLines(cat, n);
  const latest = profileRefs(cat).filter((r) => r.startsWith(`${n}@`)).pop();
  if (latest) return profileLines(cat, latest);
  if (cat.unsupported[n]) return [`${n} is not a bundle`, `  ${cat.unsupported[n]}`];
  throw problem('WEBKIT-CAP-001', `"${name}" is not a bundle, core_read view, core_api function, capability or profile`, {
    hint: suggest(cat, n) || 'webkit-plugin capabilities list',
  });
}

/** "did you mean" hint for an unknown name ('' when nothing is close). */
export function suggest(cat, n) {
  const names = [...Object.keys(cat.bundles), ...Object.keys(cat.core_read), ...Object.keys(cat.functions || {}), ...Object.keys(cat.capabilities), ...profileRefs(cat)];
  const parts = n.toLowerCase().split(/[._@:-]+/).filter((p) => p.length > 2);
  const close = names.filter((x) => parts.some((p) => x.includes(p))).sort();
  return close.length ? `did you mean ${close.slice(0, 6).join(', ')}? (webkit-plugin capabilities list)` : '';
}
