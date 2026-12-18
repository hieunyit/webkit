// `webkit-plugin explain <plugin>` (plan v2 §7.1): the effective capability set of one plugin (profile bundles
// expanded), what each grant allows, its approval hash and whether it needs re-approval compared with the reviewed
// snapshot in git. Read-only.
import { loadCapabilityCatalog } from './profiles.mjs';
import { approvalHash, explainChanges, formatChanges } from './capabilities.mjs';
import { loadTarget, snapshotEntry, gitSnapshot, workingSnapshot } from './target.mjs';
import { problem } from './problems.mjs';

/** What a core_read view lets the plugin do, in the words of plan v2 §7.1. */
const VIEW_LABEL = {
  users_public: 'Read public users (id, name, status)',
  users_directory: 'Search and page users',
  users_contact: 'Read private contact information (e-mail)',
  groups_public: 'Read and search groups',
  group_members_public: 'Read membership',
  group_member_counts: 'Count group members',
};

const AREAS = [
  ['Directory', (v) => !v.startsWith('stats_')],
  ['Reporting (system statistics)', (v) => v.startsWith('stats_')],
];

/** Bundle of the plugin's `use` that grants core_read view (''). */
function viaBundle(cat, p, view) {
  const prof = cat.profiles[p.declared?.profile];
  return (p.declared?.use || []).find((b) => prof?.bundles[b]?.core_read?.includes(view)) || '';
}

/** Bundle of the catalog that would grant view, for the hint of a missing one. */
function bundleFor(cat, view) {
  return Object.keys(cat.bundles)
    .sort()
    .find((b) => Object.values(cat.profiles).some((pr) => pr.bundles[b]?.core_read?.includes(view)));
}

export function explainLines(root, id, { base = 'HEAD' } = {}) {
  const cat = loadCapabilityCatalog();
  const { p } = loadTarget(root, id);
  if (p.errors.length) {
    throw problem('WEBKIT-MANIFEST-001', `plugins/${id}/plugin.yaml is invalid:\n- ${p.errors.join('\n- ')}`, { hint: `webkit-plugin doctor ${id}` });
  }
  const m = p.manifest;
  const c = m.capabilities;
  const iso = m.isolation || 'isolated';
  const mode = m.approval_mode || (iso === 'remote' ? 'ui' : 'git');
  const coreRead = new Set(c.core_read || []);
  const yes = (s) => `  ✓ ${s}`;
  const no = (s) => `  ✗ ${s}`;
  const out = [
    `Plugin       ${id}  (${m.name?.en || m.name?.vi || id} ${m.version})`,
    `Isolation    ${iso}${iso === 'isolated' ? ` (own DB role and schema ${id}, own connection pool, tier ${m.tier || 'standard'})` : iso === 'trusted' ? ' (core DB role and pool: reviewed like core code)' : ''}`,
    `Profile      ${p.declared?.profile || 'none (explicit capabilities)'}${p.declared?.use?.length ? `  use: ${p.declared.use.join(', ')}` : ''}`,
    `Approval     ${mode === 'git' ? 'git (plugins.capabilities.json, CODEOWNERS review, approved by the deploy)' : 'ui (a super admin approves in the Plugins page)'}`,
  ];
  for (const [title, match] of AREAS) {
    const views = Object.keys(cat.core_read).filter(match);
    if (!views.some((v) => coreRead.has(v)) && title.startsWith('Reporting')) continue;
    out.push('', title);
    for (const v of views.sort((a, b) => Number(coreRead.has(b)) - Number(coreRead.has(a)) || a.localeCompare(b))) {
      const o = cat.core_read[v];
      const label = (VIEW_LABEL[v] || o.summary || v).padEnd(44);
      const meta = `${v.padEnd(22)} ${o.risk}`;
      if (coreRead.has(v)) {
        const via = viaBundle(cat, p, v);
        out.push(yes(`${label} ${meta}  ${via ? `via ${via}` : 'core_read'}${o.personal_data.length ? `  personal data: ${o.personal_data.join(', ')}` : ''}`));
      } else {
        const b = o.risk < 'L3' ? bundleFor(cat, v) : '';
        out.push(no(`${label} ${meta}  add: webkit-plugin add capability ${b || v}`));
      }
    }
  }
  out.push('', 'Core functions');
  for (const k of Object.keys(cat.capabilities).sort()) {
    const v = c[k];
    const has = Array.isArray(v) ? v.length > 0 : !!v;
    const what = `${k}${Array.isArray(v) && v.length ? `: ${v.join(', ')}` : ''}`.padEnd(44);
    out.push(has ? yes(`${what} core_api.${cat.capabilities[k].object} ${cat.capabilities[k].risk}`) : no(`${what} core_api.${cat.capabilities[k].object}`));
  }
  const other = ['routes', 'permissions', 'resources', 'events_subscribe', 'secrets', 'settings', 'csv_exports', 'saved_filters', 'slots', 'datasets', 'datasets_read', 'plugin_read', 'exports', 'core_references', 'mcp_tools', 'integrations']
    .filter((k) => c[k]?.length)
    .map((k) => `  ${k.padEnd(16)} ${c[k].join(', ')}`);
  for (const k of ['personal_data', 'search']) if (c[k]) other.push(`  ${k.padEnd(16)} true`);
  if (c.storage) other.push(`  ${'storage'.padEnd(16)} quota ${c.storage.quota_mb ?? 0} MB, ${c.storage.max_object_mb ?? 0} MB per object`);
  if (c.public_routes?.length) other.push(`  ${'public_routes'.padEnd(16)} ${c.public_routes.map((r) => `${r.method} ${r.path}`).join(', ')}`);
  if (other.length) out.push('', 'Other capabilities', ...other);
  out.push('', 'Network');
  out.push(...(c.egress?.length ? c.egress.map((e) => yes(`${e.host}:${(e.ports?.length ? e.ports : [443]).join(',')}`)) : ['  none (no capabilities.egress: outbound HTTP is refused)']));

  const entry = snapshotEntry(p);
  const hash = approvalHash(entry, id);
  out.push('', 'Approval', `  hash         ${hash}`);
  const work = workingSnapshot(root);
  const workEntry = work?.plugins?.[id];
  if (!workEntry) out.push(`  snapshot     ✗ plugins.capabilities.json has no entry for ${id}: run webkit-plugin sync`);
  else if (approvalHash(workEntry, id) !== hash) out.push('  snapshot     ✗ plugins.capabilities.json is out of date: run webkit-plugin sync');
  else out.push('  snapshot     ✓ plugins.capabilities.json is up to date');
  const git = gitSnapshot(root, base);
  if (!git.doc) {
    out.push(`  vs ${base.padEnd(9)} ? no reviewed snapshot (${git.error || 'not in git'}): a new plugin needs approval`);
  } else {
    const changes = explainChanges({ plugins: git.doc.plugins?.[id] ? { [id]: git.doc.plugins[id] } : {} }, { plugins: { [id]: entry } });
    const ch = changes[0];
    if (!ch) out.push(`  vs ${base.padEnd(9)} ✓ current capabilities approved (unchanged since ${base})`);
    else if (ch.change === 'metadata') out.push(`  vs ${base.padEnd(9)} ✓ metadata only (approval hash unchanged): no re-approval`);
    else {
      out.push(`  vs ${base.padEnd(9)} ✗ ${ch.change === 'added' ? 'new plugin: needs approval' : 're-approval needed (approval hash changes)'}`);
      out.push(...formatChanges(changes).slice(1).map((l) => `     ${l.trim()}`));
    }
  }
  out.push('', `Configuration problems and SDK use: webkit-plugin doctor ${id}`);
  return out;
}
