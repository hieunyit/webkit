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
    for (const key of Object.keys(field)) if (!['name', 'type', 'required', 'label', 'values'].includes(key)) throw new CliError(at + '.' + key + ' is unsupported');
    const { name, type, required = false, label, values } = field;
    if (typeof name !== 'string' || !/^[a-z][a-z0-9_]{0,39}$/.test(name) || RESERVED.has(name)) throw new CliError(at + '.name is invalid or reserved');
    if (seen.has(name)) throw new CliError(at + '.name duplicates "' + name + '"');
    seen.add(name);
    if (!TYPES.has(type)) throw new CliError(at + '.type must be one of ' + [...TYPES].join(', '));
    if (typeof required !== 'boolean') throw new CliError(at + '.required must be boolean');
    if (!label || typeof label.vi !== 'string' || !label.vi.trim() || typeof label.en !== 'string' || !label.en.trim() || label.vi.length > 120 || label.en.length > 120) {
      throw new CliError(at + '.label must contain non-empty vi and en labels (max 120 characters)');
    }
    for (const key of Object.keys(label)) if (!['vi', 'en'].includes(key)) throw new CliError(at + '.label.' + key + ' is unsupported');
    if (type === 'enum') {
      if (!Array.isArray(values) || values.length < 1 || values.length > 20 || values.some((v) => typeof v !== 'string' || !/^[a-z][a-z0-9_-]{0,39}$/.test(v)) || new Set(values).size !== values.length) {
        throw new CliError(at + '.values must be 1-20 unique enum identifiers');
      }
    } else if (values !== undefined) throw new CliError(at + '.values is only valid for enum fields');
    return { name, type, required, label: { vi: label.vi.trim(), en: label.en.trim() }, ...(type === 'enum' ? { values } : {}) };
  });
}
