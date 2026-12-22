// Canonical capability set, approval hash and readable capability diff (PR-06).
//
// canonicalCapabilities and approvalHash build byte for byte the JSON that Go hashes (module.Capabilities.Canonical,
// module.PluginManifest.ApprovalHash): the CLI can tell a permission change (new approval hash: pending_approval after
// deploy) from a metadata-only change (version, name, description, order, comments: no re-approval). The fixtures of
// test/fixtures/profiles are checked by both `node --test` and `go test ./go/module`, so the two cannot drift.
import crypto from 'node:crypto';
import { CliError } from './util.mjs';
import { loadCapabilityCatalog } from './profiles.mjs';

/** Go's sort.Strings order: bytes of the UTF-8 encoding. */
export const goCompare = (a, b) => Buffer.compare(Buffer.from(a), Buffer.from(b));

/** Sorted (Go order), deduplicated copy of a string list. */
export const sortedUnique = (v = []) => [...new Set(v)].sort(goCompare);

const isEmpty = (v) => v === undefined || v === null || (Array.isArray(v) && v.length === 0);

/**
 * Capabilities as module.Capabilities.Canonical returns them, keys in the order of the Go struct (json.Marshal keeps
 * it). `use` is dropped: callers pass the expanded set.
 */
export function canonicalCapabilities(c = {}) {
  const s = (v) => sortedUnique(v || []);
  const out = {
    routes: s(c.routes),
    public_routes: (c.public_routes || [])
      .map((r) => ({ method: r.method ?? '', path: r.path ?? '', reason: r.reason ?? '' }))
      .sort((a, b) => goCompare(`${a.method} ${a.path}`, `${b.method} ${b.path}`) || goCompare(a.reason, b.reason)),
    permissions: s(c.permissions),
    resources: s(c.resources),
    audit_actions: s(c.audit_actions),
    events_publish: s(c.events_publish),
    events_subscribe: s(c.events_subscribe),
    jobs: s(c.jobs),
    core_read: s(c.core_read),
    egress: (c.egress || [])
      .map((e) => ({ host: String(e.host ?? '').toLowerCase(), ports: [...new Set(e.ports?.length ? e.ports : [443])].sort((x, y) => x - y) }))
      .sort((a, b) => goCompare(a.host, b.host) || comparePorts(a.ports, b.ports)),
    secrets: s(c.secrets),
    personal_data: !!c.personal_data,
    csv_exports: s(c.csv_exports),
    search: !!c.search,
    saved_filters: s(c.saved_filters),
    slots: s(c.slots),
    settings: s(c.settings),
    notify: !!c.notify,
  };
  // HumanTx uses omitempty to preserve every existing approval hash when the capability is disabled.
  if (c.human_tx) out.human_tx = true;
  if (c.machine_tx) out.machine_tx = true;
  if (c.storage) out.storage = { quota_mb: c.storage.quota_mb ?? 0, max_object_mb: c.storage.max_object_mb ?? 0, max_objects: c.storage.max_objects ?? 0 };
  // omitempty in Go: absent when empty, so sets without them keep their hash
  // integrations (A4): operator-configured integration profile ids, after mcp_tools like the Go struct
  for (const k of ['plugin_read', 'exports', 'core_references', 'datasets', 'datasets_read', 'mcp_tools', 'integrations']) {
    if (!isEmpty(c[k])) out[k] = s(c[k]);
  }
  return out;
}

function comparePorts(a, b) {
  for (let i = 0; i < a.length && i < b.length; i++) if (a[i] !== b[i]) return a[i] - b[i];
  return a.length - b.length;
}

const DURATION_UNITS = { ns: 1, us: 1e3, 'µs': 1e3, 'μs': 1e3, ms: 1e6, s: 1e9, m: 60e9, h: 3600e9 };

/** time.ParseDuration as nanoseconds (BigInt); yaml.v3 refuses integers for a time.Duration, so does this. */
export function parseDuration(v, at = 'duration') {
  if (v === undefined || v === null) return 0n;
  if (typeof v !== 'string') throw new CliError(`${at}: ${JSON.stringify(v)} must be a duration string such as "30s" (the Go loader refuses numbers)`);
  let s = v;
  let neg = false;
  if (s[0] === '-' || s[0] === '+') {
    neg = s[0] === '-';
    s = s.slice(1);
  }
  if (s === '0') return 0n;
  if (s === '') throw new CliError(`${at}: invalid duration ${JSON.stringify(v)}`);
  let total = 0n;
  const re = /^([0-9]*)(?:\.([0-9]*))?(ns|us|µs|μs|ms|s|m|h)/;
  while (s) {
    const m = re.exec(s);
    if (!m || (m[1] === '' && (m[2] ?? '') === '')) throw new CliError(`${at}: invalid duration ${JSON.stringify(v)}`);
    const unit = DURATION_UNITS[m[3]];
    total += BigInt(m[1] || '0') * BigInt(unit);
    if (m[2]) {
      // Go: v += int64(float64(f) * (float64(unit) / scale))
      total += BigInt(Math.trunc(Number(m[2]) * (unit / 10 ** m[2].length)));
    }
    s = s.slice(m[0].length);
  }
  return neg ? -total : total;
}

/** A float64 as encoding/json writes it. */
export function goFloat(x) {
  if (!Number.isFinite(x)) throw new CliError(`invalid number ${x}`);
  const a = Math.abs(x);
  // Go: 'e' format outside [1e-6, 1e21), exponent without a leading zero ("5e-7", "1e+21"): what toExponential writes
  if (a !== 0 && (a < 1e-6 || a >= 1e21)) return x.toExponential();
  return String(x);
}

/** encoding/json string escaping (HTML-safe: <, >, & and U+2028/2029 as \u escapes). */
const goString = (s) => JSON.stringify(s).replace(/[<>&\u2028\u2029]/g, (ch) => `\\u${ch.charCodeAt(0).toString(16).padStart(4, '0')}`);

/** JSON as Go's json.Marshal writes plain values (no spaces; keys in insertion order). */
export function goJSON(v) {
  if (v === null || v === undefined) return 'null';
  if (typeof v === 'bigint') return v.toString();
  if (typeof v === 'number') return Number.isInteger(v) && Math.abs(v) < 1e21 ? String(v) : goFloat(v);
  if (typeof v === 'boolean') return String(v);
  if (typeof v === 'string') return goString(v);
  if (Array.isArray(v)) return `[${v.map(goJSON).join(',')}]`;
  if (v instanceof RawFloat) return goFloat(v.x);
  return `{${Object.entries(v).map(([k, x]) => `${goString(k)}:${goJSON(x)}`).join(',')}}`;
}

class RawFloat {
  constructor(x) {
    this.x = x;
  }
}

/** module.PluginLimits as json.Marshal writes it (durations in nanoseconds). */
function limitsDoc(l = {}, at = 'limits') {
  const int = (k) => l[k] ?? 0;
  const dur = (k) => parseDuration(l[k], `${at}.${k}`);
  return {
    concurrency: int('concurrency'),
    timeout: dur('timeout'),
    db_pool: int('db_pool'),
    job_workers: int('job_workers'),
    rate_limit: new RawFloat(l.rate_limit ?? 0),
    burst: int('burst'),
    statement_timeout: dur('statement_timeout'),
    lock_timeout: dur('lock_timeout'),
    idle_in_transaction_timeout: dur('idle_in_transaction_timeout'),
  };
}

const sha256 = (s) => crypto.createHash('sha256').update(s, 'utf8').digest('hex');

/** "sha256:<hex>" of the canonical capabilities (module.Capabilities.Hash, the legacy hash). */
export const capabilitiesHash = (caps) => `sha256:${sha256(goJSON(canonicalCapabilities(caps)))}`;

/**
 * module.PluginManifest.ApprovalHash of an expanded manifest or of a plugins.capabilities.json entry (same field
 * names). routes defaults to ["/<id>"] as in ParseManifest / ParseGitApprovals.
 */
export function approvalHash(m, id = m.id) {
  const caps = { ...(m.capabilities || {}) };
  if (!caps.routes?.length && id) caps.routes = [`/${id}`];
  const doc = {
    capabilities: canonicalCapabilities(caps),
    can_disable: m.can_disable ?? true,
    critical: !!m.critical,
    security_relevant: !!m.security_relevant,
    default_enabled: !!m.default_enabled,
    requires: sortedUnique(m.requires),
    provides_services: sortedUnique(m.provides_services),
    requires_services: sortedUnique(m.requires_services),
    dependencies: sortedUnique(m.dependencies),
  };
  // omitempty: as written, so a manifest without them keeps its hash (R1)
  for (const k of ['isolation', 'approval_mode', 'tier']) if (m[k]) doc[k] = m[k];
  doc.limits = limitsDoc(m.limits);
  doc.csv_lists = sortedUnique(m.backend?.csv_lists);
  doc.webkit_compat = m.webkit_compat ?? '';
  return `sha256v2:${sha256(goJSON(doc))}`;
}

/**
 * The capabilities block of a plugins.capabilities.json entry: the canonical set without what does not change it
 * (empty lists, false flags), so a manifest written with `use`, with explicit fields, in another order or with
 * `notify: false` spelled out all give the same snapshot. Go reads it back through yaml into module.Capabilities:
 * the approval hash is unchanged by this normalisation.
 */
export function snapshotCapabilities(caps) {
  const canon = canonicalCapabilities(caps);
  const out = {};
  for (const [k, v] of Object.entries(canon)) {
    if (v === false || isEmpty(v)) continue;
    out[k] = v;
  }
  return out;
}

// ---------------------------------------------------------------- readable diff

/** Capability kinds that open attack surface or reach data outside the plugin's schema (admin UI: SENSITIVE). */
const SENSITIVE = new Set(['public_routes', 'egress', 'integrations', 'secrets', 'personal_data', 'core_read', 'plugin_read', 'core_references', 'datasets_read', 'events_subscribe', 'use']);

/** Risk notes of one capability value: catalog risk and personal data, or "sensitive" for a sensitive kind. */
export function riskOf(kind, value, cat = loadCapabilityCatalog()) {
  if (kind === 'core_read' && cat.core_read[value]) {
    const o = cat.core_read[value];
    return { risk: o.risk, personal_data: o.personal_data };
  }
  if (kind === 'datasets_read' && cat.datasets_read?.[value]) {
    const o = cat.datasets_read[value];
    return { risk: o.risk, personal_data: o.personal_data, sensitive: true };
  }
  if (cat.capabilities[kind]) return { risk: cat.capabilities[kind].risk, personal_data: cat.capabilities[kind].personal_data };
  return { sensitive: SENSITIVE.has(kind) };
}

const display = (v) => (typeof v === 'string' ? v : JSON.stringify(v));

function flatEntry(entry) {
  const out = new Map(); // "kind\u0000value" -> {kind, value}
  if (!entry) return out;
  const put = (kind, v) => out.set(`${kind}\u0000${display(v)}`, { kind, value: display(v) });
  for (const [k, v] of Object.entries(entry.capabilities || {})) {
    if (Array.isArray(v)) v.forEach((x) => put(k, x));
    else put(k, v);
  }
  for (const [k, v] of Object.entries(entry)) {
    if (k === 'capabilities' || k === 'version') continue;
    if (Array.isArray(v)) v.forEach((x) => put(k, x));
    else if (v && typeof v === 'object') for (const [sk, sv] of Object.entries(v)) put(`${k}.${sk}`, sv);
    else put(k, v);
  }
  return out;
}

/**
 * Per plugin: what an approver must look at between two plugins.capabilities.json documents (approved = base,
 * declared = head). permission is true when the approval hash changes (pending_approval after deploy); false means a
 * metadata-only change (version), which needs no re-approval.
 */
export function explainChanges(base, head, cat = loadCapabilityCatalog()) {
  const b = base?.plugins || {};
  const h = head?.plugins || {};
  const out = [];
  for (const id of [...new Set([...Object.keys(b), ...Object.keys(h)])].sort()) {
    const before = b[id];
    const after = h[id];
    const hb = before ? approvalHash(before, id) : '';
    const ha = after ? approvalHash(after, id) : '';
    const fb = flatEntry(before);
    const fa = flatEntry(after);
    const items = [];
    for (const [k, x] of fa) if (!fb.has(k)) items.push({ op: '+', ...x, ...riskOf(x.kind, x.value, cat) });
    for (const [k, x] of fb) if (!fa.has(k)) items.push({ op: '-', ...x, ...riskOf(x.kind, x.value, cat) });
    items.sort((x, y) => goCompare(x.kind, y.kind) || (x.op === y.op ? 0 : x.op === '+' ? -1 : 1) || goCompare(x.value, y.value));
    if (before && after && hb === ha && before.version === after.version && !items.length) continue;
    const change = !before ? 'added' : !after ? 'removed' : hb !== ha ? 'permission' : 'metadata';
    out.push({ id, change, before: hb, after: ha, version: [before?.version ?? '', after?.version ?? ''], items });
  }
  return out;
}

const riskLabel = (x) => {
  const notes = [];
  if (x.risk) notes.push(x.risk);
  if (x.personal_data?.length) notes.push(`personal data: ${x.personal_data.join(', ')}`);
  if (x.sensitive) notes.push('sensitive');
  return notes.length ? `  [${notes.join('; ')}]` : '';
};

/** Plain-text lines of explainChanges (sync output, check report). */
export function formatChanges(changes, { markdown = false } = {}) {
  const lines = [];
  const short = (hh) => (hh ? `${hh.slice(0, 18)}…` : 'none');
  for (const c of changes) {
    const head = {
      added: `${c.id}: new plugin, needs approval (${short(c.after)})`,
      removed: `${c.id}: removed`,
      permission: `${c.id}: permission change, re-approval needed (approval hash ${short(c.before)} -> ${short(c.after)})`,
      metadata: `${c.id}: metadata only (${c.version[0] !== c.version[1] ? `version ${c.version[0]} -> ${c.version[1]}` : 'snapshot formatting'}), approval hash unchanged, no re-approval`,
    }[c.change];
    lines.push(markdown ? `- **${head}**` : head);
    if (c.change === 'metadata' || c.change === 'removed') continue;
    for (const x of c.items) {
      const high = x.op === '+' && (x.risk >= 'L3' || x.sensitive) ? ' !' : '';
      const l = `${x.op} ${x.kind}: ${x.value}${riskLabel(x)}${high}`;
      lines.push(markdown ? `  - \`${l}\`` : `    ${l}`);
    }
  }
  return lines;
}
