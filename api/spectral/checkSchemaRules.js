const SNAKE_RE = /^[a-z][a-z0-9_]*$/;
const QUERY_SNAKE_RE = /^[a-z][a-z0-9_.]*$/;
const ENUM_SNAKE_RE = /^[a-z][a-z0-9_]*$/;
const HTTP_METHODS = ['get', 'post', 'put', 'patch', 'delete'];

const NON_RESOURCE_SCHEMA_RE = /(Request|Patch|Input|Create|Update|Filter|Ref|Options|Summary|Check|Row|Problem|Page|Error|Action|Result|Counts?)$/;
const ACTION_BOOLEAN_EXEMPT = new Set(['dry_run', 'skip_errors', 'all', 'include_total', 'include_inherited', 'recursive']);

function isTimestampSchema(schema) {
  if (!schema || typeof schema !== 'object') return false;
  if (schema.format === 'date-time') return true;
  if (typeof schema.$ref === 'string' && schema.$ref.endsWith('/Timestamp')) return true;
  if (Array.isArray(schema.anyOf) && schema.anyOf.some(isTimestampSchema)) return true;
  if (Array.isArray(schema.oneOf) && schema.oneOf.some(isTimestampSchema)) return true;
  return false;
}

function isBooleanSchema(schema) {
  if (!schema || typeof schema !== 'object') return false;
  if (schema.type === 'boolean') return true;
  if (Array.isArray(schema.type) && schema.type.includes('boolean')) return true;
  return false;
}

function isNullableSchema(schema) {
  if (!schema || typeof schema !== 'object') return false;
  if (schema.nullable === true) return true;
  if (Array.isArray(schema.type) && schema.type.includes('null')) return true;
  return false;
}

function walkSchema(schema, path, ctx, visitor) {
  if (!schema || typeof schema !== 'object') return;
  if (schema['x-protocol'] === 'scim' || schema['x-external-schema'] === true) return;

  visitor(schema, path, ctx);

  if (schema.properties && typeof schema.properties === 'object') {
    for (const [propName, propSchema] of Object.entries(schema.properties)) {
      walkSchema(propSchema, [...path, 'properties', propName], { ...ctx, propName, parentSchema: schema }, visitor);
    }
  }
  if (schema.items && typeof schema.items === 'object') {
    walkSchema(schema.items, [...path, 'items'], { ...ctx, propName: null }, visitor);
  }
  for (const key of ['allOf', 'anyOf', 'oneOf']) {
    if (Array.isArray(schema[key])) {
      schema[key].forEach((sub, idx) => walkSchema(sub, [...path, key, idx], { ...ctx, propName: null }, visitor));
    }
  }
}

module.exports = function checkSchemaRules(doc, opts) {
  if (!doc || typeof doc !== 'object') return [];
  const results = [];
  const mode = opts && opts.mode;

  if (mode === 'error-code-prefix') {
    const mod = doc['x-module'];
    if (mod && mod !== 'core') {
      const prefix = `${mod}.`;
      if (Array.isArray(doc['x-error-codes'])) {
        doc['x-error-codes'].forEach((code, idx) => {
          if (typeof code === 'string' && !code.startsWith(prefix)) {
            results.push({
              message: `Module error code "${code}" must start with "${prefix}"`,
              path: ['x-error-codes', idx],
            });
          }
        });
      }
    }
    return results;
  }

  const schemas = (doc.components && doc.components.schemas) || {};

  if (mode === 'readonly') {
    for (const [name, schema] of Object.entries(schemas)) {
      if (!schema || typeof schema !== 'object') continue;
      if (schema['x-protocol'] === 'scim' || schema['x-external-schema'] === true || schema['x-not-resource'] === true) continue;
      if (NON_RESOURCE_SCHEMA_RE.test(name)) continue;
      const props = schema.properties || {};
      for (const field of ['id', 'created_at', 'updated_at']) {
        if (props[field] && props[field].readOnly !== true) {
          results.push({
            message: `Property "${field}" on schema "${name}" must be marked readOnly: true`,
            path: ['components', 'schemas', name, 'properties', field],
          });
        }
      }
    }
    return results;
  }

  const visitSchema = (schema, path, ctx) => {
    const propName = ctx.propName;
    if (mode === 'snake-case' && propName) {
      if (!SNAKE_RE.test(propName)) {
        results.push({
          message: `Property "${propName}" must be snake_case`,
          path,
        });
      }
    }
    if (mode === 'timestamp-suffix' && propName) {
      const isTs = isTimestampSchema(schema);
      const hasAt = propName.endsWith('_at') || propName.endsWith('_until');
      if (isTs && !hasAt) {
        results.push({
          message: `Timestamp property "${propName}" must end with _at`,
          path,
        });
      }
      if (propName.endsWith('_at') && !isTs) {
        results.push({
          message: `Property "${propName}" ending with _at must have format: date-time`,
          path,
        });
      }
    }
    if (mode === 'boolean-prefix' && propName) {
      if (isBooleanSchema(schema)) {
        if (isNullableSchema(schema)) {
          results.push({
            message: `Boolean property "${propName}" must not be nullable`,
            path,
          });
        }
        // x-config-keys: the properties are configuration keys named by the spec (e.g. policies.mfa_required of
        // §8, settings sections of GET/PATCH /settings), not resource fields; their names are fixed by the spec.
        const parentExempt =
          ctx.parentSchema && (ctx.parentSchema['x-action-input'] === true || ctx.parentSchema['x-config-keys'] === true);
        if (!parentExempt && !ACTION_BOOLEAN_EXEMPT.has(propName) && !propName.startsWith('is_') && !propName.startsWith('has_')) {
          results.push({
            message: `Boolean property "${propName}" must start with is_ or has_`,
            path,
          });
        }
      }
    }
    if (mode === 'enum-snake') {
      if (Array.isArray(schema.enum) && schema['x-format-enum'] !== true) {
        schema.enum.forEach((val, idx) => {
          if (typeof val === 'string' && !ENUM_SNAKE_RE.test(val)) {
            results.push({
              message: `Enum value "${val}" must be lowercase snake_case`,
              path: [...path, 'enum', idx],
            });
          }
        });
      }
    }
  };

  for (const [name, schema] of Object.entries(schemas)) {
    walkSchema(schema, ['components', 'schemas', name], { propName: null }, visitSchema);
  }

  // Also check parameters and inline request/response schemas in paths
  if (doc.paths && typeof doc.paths === 'object') {
    for (const [pathKey, pathItem] of Object.entries(doc.paths)) {
      if (!pathItem || typeof pathItem !== 'object') continue;
      if (pathItem['x-protocol'] === 'scim' || pathItem['x-browser-flow'] === true) continue;

      const checkParamList = (params, basePath) => {
        if (!Array.isArray(params)) return;
        params.forEach((p, idx) => {
          if (!p || p.$ref) return;
          if (mode === 'snake-case') {
            if (p.in === 'path' && !SNAKE_RE.test(p.name)) {
              results.push({ message: `Path parameter "${p.name}" must be snake_case`, path: [...basePath, idx, 'name'] });
            }
            if (p.in === 'query' && !QUERY_SNAKE_RE.test(p.name)) {
              results.push({ message: `Query parameter "${p.name}" must be snake_case`, path: [...basePath, idx, 'name'] });
            }
          }
          if (p.schema) {
            walkSchema(p.schema, [...basePath, idx, 'schema'], { propName: null }, visitSchema);
          }
        });
      };

      checkParamList(pathItem.parameters, ['paths', pathKey, 'parameters']);

      for (const method of HTTP_METHODS) {
        const op = pathItem[method];
        if (!op || typeof op !== 'object') continue;
        if (op['x-protocol'] === 'scim' || op['x-browser-flow'] === true) continue;
        checkParamList(op.parameters, ['paths', pathKey, method, 'parameters']);

        if (op.requestBody && op.requestBody.content) {
          for (const [mt, media] of Object.entries(op.requestBody.content)) {
            if (media && media.schema) {
              walkSchema(media.schema, ['paths', pathKey, method, 'requestBody', 'content', mt, 'schema'], { propName: null }, visitSchema);
            }
          }
        }
        if (op.responses) {
          for (const [code, resp] of Object.entries(op.responses)) {
            if (resp && resp.content) {
              for (const [mt, media] of Object.entries(resp.content)) {
                if (media && media.schema) {
                  walkSchema(media.schema, ['paths', pathKey, method, 'responses', code, 'content', mt, 'schema'], { propName: null }, visitSchema);
                }
              }
            }
          }
        }
      }
    }
  }

  // Also check reusable parameters in components.parameters
  if (doc.components && doc.components.parameters) {
    for (const [pKey, p] of Object.entries(doc.components.parameters)) {
      if (!p || typeof p !== 'object') continue;
      if (mode === 'snake-case') {
        if (p.in === 'path' && !SNAKE_RE.test(p.name)) {
          results.push({ message: `Path parameter "${p.name}" must be snake_case`, path: ['components', 'parameters', pKey, 'name'] });
        }
        if (p.in === 'query' && !QUERY_SNAKE_RE.test(p.name)) {
          results.push({ message: `Query parameter "${p.name}" must be snake_case`, path: ['components', 'parameters', pKey, 'name'] });
        }
      }
      if (p.schema) {
        walkSchema(p.schema, ['components', 'parameters', pKey, 'schema'], { propName: null }, visitSchema);
      }
    }
  }

  return results;
};
