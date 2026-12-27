// Capability profiles (PR-06, docs/vi/guides/plugin-profiles.md): `profile: <id>@<version>` + `capabilities.use: [...]`
// expanded into the explicit capabilities they stand for, exactly as module.PluginManifest.ExpandProfile does in Go.
// The bundles come from capability-catalog.json, generated from contracts/core-api/profiles.yaml and catalog.yaml by
// `make core-api-gen` (never edited by hand; the Go test of contracts/core-api checks it is not stale).
import fs from 'node:fs';
import path from 'node:path';
import { TOOL_DIR } from './util.mjs';

export const CATALOG_FILE = 'capability-catalog.json';

let cached;
/** The generated capability catalog: { core_read, capabilities, profiles, unsupported, bundles }. */
export function loadCapabilityCatalog() {
  cached ??= JSON.parse(fs.readFileSync(path.join(TOOL_DIR, CATALOG_FILE), 'utf8'));
  return cached;
}

const REF_RE = /^([a-z][a-z0-9_]*)@([1-9][0-9]*)$/;
const ID_RE = /^[a-z][a-z0-9_]*$/;

/** Profile refs, sorted. */
export const profileRefs = (cat = loadCapabilityCatalog()) => Object.keys(cat.profiles).sort();

/** { profile } or { error } for a `profile:` value (same rules and wording as corecatalog.ProfileSet.Lookup). */
export function lookupProfile(ref, cat = loadCapabilityCatalog()) {
  if (!REF_RE.test(ref)) {
    let hint = '';
    if (ID_RE.test(ref)) {
      const versions = profileRefs(cat).filter((r) => r.startsWith(`${ref}@`)).map((r) => Number(r.split('@')[1]));
      if (versions.length) hint = ` (e.g. ${ref}@${Math.max(...versions)})`;
    }
    return { error: `profile "${ref}" must be <profile>@<version>${hint}: a profile is pinned to a version` };
  }
  const profile = cat.profiles[ref];
  if (!profile) return { error: `profile "${ref}" does not exist (known: ${profileRefs(cat).join(', ')})` };
  return { profile };
}

/** Why bundle id cannot be used in profile ref ('' when it can); corecatalog.ProfileSet.UseError. */
export function useError(ref, id, cat = loadCapabilityCatalog()) {
  const p = cat.profiles[ref];
  const ids = Object.keys(p.bundles).sort();
  if (p.bundles[id]) return '';
  if (cat.unsupported[id]) return `"${id}" is not a bundle: ${cat.unsupported[id]}`;
  const other = profileRefs(cat).find((r) => cat.profiles[r].bundles[id]);
  if (other) return `"${id}" is not in profile ${ref} (it is in ${other}; bundles of ${ref}: ${ids.join(', ')})`;
  return `"${id}" is not a bundle of profile ${ref} (bundles: ${ids.join(', ')})`;
}

/**
 * Expands manifest.capabilities.use (bundles of manifest.profile) into the explicit fields. Returns { manifest, errors }:
 * a copy without `use` (the snapshot and the approval hash only ever see the expansion) and the problems found. An
 * unknown, unsupported or other-profile bundle is an error, never ignored.
 */
export function expandProfile(manifest, cat = loadCapabilityCatalog()) {
  const m = structuredClone(manifest);
  const errors = [];
  const caps = (m.capabilities ??= {});
  const use = caps.use || [];
  delete caps.use;
  if (!m.profile) {
    if (use.length) errors.push(`capabilities.use needs profile: <profile>@<version> (known: ${profileRefs(cat).join(', ')})`);
    return { manifest: m, errors };
  }
  const { profile, error } = lookupProfile(m.profile, cat);
  if (error) return { manifest: m, errors: [`profile: ${error}`] };
  if ((m.isolation || 'isolated') !== 'isolated') {
    errors.push(`profile ${m.profile} is for isolation: isolated plugins (isolation is ${m.isolation})`);
  }
  for (const id of use) {
    const e = useError(m.profile, id, cat);
    if (e) {
      errors.push(`capabilities.use: ${e}`);
      continue;
    }
    const b = profile.bundles[id];
    for (const v of b.core_read || []) {
      caps.core_read ??= [];
      if (!caps.core_read.includes(v)) caps.core_read.push(v);
    }
    for (const d of b.datasets_read || []) {
      caps.datasets_read ??= [];
      if (!caps.datasets_read.includes(d)) caps.datasets_read.push(d);
    }
    if (b.notify) caps.notify = true;
  }
  return { manifest: m, errors };
}
