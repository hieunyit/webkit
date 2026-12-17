import fs from 'node:fs';
import { CliError } from './util.mjs';

const RESERVED = new Set(['id', 'name', 'status', 'version', 'created_at', 'updated_at', 'attributes']);
const TYPES = new Set(['string', 'integer', 'number', 'boolean', 'enum']);

/** Load and strictly validate the bounded custom-field profile consumed by the curated CRUD generator. */
export function loadFields(file) {
  let parsed;
  try {
    parsed = JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch (error) {
    throw new CliError('cannot read fields JSON ' + file + ': ' + error.message);
  }
  if (!Array.isArray(parsed) && (!parsed || typeof parsed !== 'object' || Object.keys(parsed).some((key) => key !== 'fields'))) {
    throw new CliError('--fields JSON must be an array or an object containing only "fields"');
  }
  const fields = Array.isArray(parsed) ? parsed : parsed.fields;
  return validateFields(fields);
}

export function validateFields(fields) {
  if (!Array.isArray(fields) || fields.length > 20) throw new CliError('--fields must contain a JSON object with a fields array (maximum 20 fields)');
  const seen = new Set();
  return fields.map((field, index) => {
    const at = '--fields.fields[' + index + ']';
    if (!field || typeof field !== 'object' || Array.isArray(field)) throw new CliError(at + ' must be an object');
    for (const key of Object.keys(field)) if (!['name', 'type', 'required', 'label', 'values', 'valueLabels'].includes(key)) throw new CliError(at + '.' + key + ' is unsupported');
    const { name, type, required = false, label, values } = field;
    if (typeof name !== 'string' || !/^[a-z][a-z0-9_]{0,39}$/.test(name) || RESERVED.has(name)) throw new CliError(at + '.name is invalid or reserved');
    if (seen.has(name)) throw new CliError(at + '.name duplicates "' + name + '"');
    seen.add(name);
    if (!TYPES.has(type)) throw new CliError(at + '.type must be one of ' + [...TYPES].join(', '));
    if (typeof required !== 'boolean') throw new CliError(at + '.required must be boolean');
    // API naming rule (Spectral wk-boolean-prefix): a boolean is named is_* or has_*.
    if (type === 'boolean' && !/^(is|has)_/.test(name)) throw new CliError(at + '.name of a boolean field must start with is_ or has_');
    if (!label || typeof label.vi !== 'string' || !label.vi.trim() || typeof label.en !== 'string' || !label.en.trim() || label.vi.length > 120 || label.en.length > 120) {
      throw new CliError(at + '.label must contain non-empty vi and en labels (max 120 characters)');
    }
    for (const key of Object.keys(label)) if (!['vi', 'en'].includes(key)) throw new CliError(at + '.label.' + key + ' is unsupported');
    // values: identifiers, or {value, label: {vi, en}} to give the choice a display name (default: the identifier).
    let ids = [];
    // valueLabels: the output of an earlier validation (pluginFiles validates again); its entries are kept.
    const valueLabels = { ...(field.valueLabels && typeof field.valueLabels === 'object' ? field.valueLabels : {}) };
    if (type === 'enum') {
      if (!Array.isArray(values) || values.length < 1 || values.length > 20) throw new CliError(at + '.values must be 1-20 unique enum identifiers');
      for (const [i, v] of values.entries()) {
        const value = typeof v === 'string' ? v : v?.value;
        if (typeof value !== 'string' || !/^[a-z][a-z0-9_-]{0,39}$/.test(value)) throw new CliError(at + '.values must be 1-20 unique enum identifiers');
        if (typeof v !== 'string') {
          const l = v.label;
          if (Object.keys(v).some((k) => k !== 'value' && k !== 'label') || !l || typeof l.vi !== 'string' || !l.vi.trim() || typeof l.en !== 'string' || !l.en.trim() || Object.keys(l).some((k) => k !== 'vi' && k !== 'en')) {
            throw new CliError(at + '.values[' + i + '] must be an identifier or {value, label: {vi, en}}');
          }
          valueLabels[value] = { vi: l.vi.trim(), en: l.en.trim() };
        }
        ids.push(value);
      }
      if (new Set(ids).size !== ids.length) throw new CliError(at + '.values must be 1-20 unique enum identifiers');
    } else if (values !== undefined) throw new CliError(at + '.values is only valid for enum fields');
    return { name, type, required, label: { vi: label.vi.trim(), en: label.en.trim() }, ...(type === 'enum' ? { values: ids, valueLabels } : {}) };
  });
}
