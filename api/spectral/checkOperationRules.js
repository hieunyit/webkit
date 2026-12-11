const HTTP_METHODS = ['get', 'post', 'put', 'patch', 'delete'];
const CAMEL_RE = /^[a-z][a-zA-Z0-9]*$/;
const PERM_RE = /^[a-z][a-z0-9_]*:[a-z][a-z0-9_]*$/;

const CORE_PERMISSIONS = new Set([
  'authenticated',
  'user:manage',
  'group:manage',
  'member:manage',
  'role:manage',
  'audit:read',
  'system:manage',
]);

function isExempt(pathItem, op) {
  return (
    (pathItem && (pathItem['x-browser-flow'] === true || pathItem['x-protocol'] === 'scim' || pathItem['x-root-path'] === true)) ||
    (op && (op['x-browser-flow'] === true || op['x-protocol'] === 'scim' || op['x-root-path'] === true))
  );
}

const CORE_EXT_PARAMS = {
  PageSize: { name: 'page_size', in: 'query' },
  PageToken: { name: 'page_token', in: 'query' },
  IfMatch: { name: 'If-Match', in: 'header' },
  IfNoneMatch: { name: 'If-None-Match', in: 'header' },
  IdempotencyKey: { name: 'Idempotency-Key', in: 'header' },
};

const CORE_EXT_PROBLEM_RESPONSES = new Set([
  'BadRequest',
  'Unauthorized',
  'Forbidden',
  'NotFound',
  'Conflict',
  'PreconditionFailed',
  'PayloadTooLarge',
  'ValidationFailed',
  'PreconditionRequired',
  'RateLimited',
]);

function resolveRef(root, ref) {
  if (!ref || typeof ref !== 'string') return null;
  if (ref.includes('core.openapi.yaml#/components/')) {
    const frag = ref.split('#/components/')[1];
    const [kind, name] = frag.split('/');
    if (kind === 'parameters' && CORE_EXT_PARAMS[name]) return CORE_EXT_PARAMS[name];
    if (kind === 'responses' && CORE_EXT_PROBLEM_RESPONSES.has(name)) {
      return { content: { 'application/problem+json': { schema: { $ref: '#/components/schemas/Problem' } } } };
    }
    return null;
  }
  if (!ref.startsWith('#/')) return null;
  const parts = ref.slice(2).split('/').map((p) => p.replace(/~1/g, '/').replace(/~0/g, '~'));
  let cur = root;
  for (const p of parts) {
    if (!cur || typeof cur !== 'object') return null;
    cur = cur[p];
  }
  return cur;
}

function collectParams(root, pathItem, op) {
  const raw = [...(pathItem.parameters || []), ...(op.parameters || [])];
  return raw.map((p) => (p && p.$ref ? resolveRef(root, p.$ref) || p : p)).filter(Boolean);
}

function hasHeader(root, headersObj, targetName) {
  if (!headersObj || typeof headersObj !== 'object') return false;
  const lower = targetName.toLowerCase();
  for (const [k, v] of Object.entries(headersObj)) {
    if (k.toLowerCase() === lower) return true;
    if (v && v.$ref && v.$ref.toLowerCase().endsWith('/' + lower)) return true;
  }
  return false;
}

function schemaReferencesProblem(schema) {
  if (!schema || typeof schema !== 'object') return false;
  if (typeof schema.$ref === 'string' && schema.$ref.endsWith('/Problem')) return true;
  if (Array.isArray(schema.allOf) && schema.allOf.some(schemaReferencesProblem)) return true;
  if (Array.isArray(schema.oneOf) && schema.oneOf.some(schemaReferencesProblem)) return true;
  return false;
}

function schemaProps(root, schema, depth = 0) {
  if (!schema || typeof schema !== 'object' || depth > 6) return {};
  if (typeof schema.$ref === 'string') return schemaProps(root, resolveRef(root, schema.$ref), depth + 1);
  let props = { ...(schema.properties || {}) };
  for (const part of schema.allOf || []) props = { ...props, ...schemaProps(root, part, depth + 1) };
  return props;
}

function schemaHasItems(root, schema) {
  return Boolean(schemaProps(root, schema).items);
}

// true: the GET of the resource path returns `version`; false: it returns an unversioned object; null: no GET.
function resourceVersioned(root, pathKey) {
  const base = pathKey.split(':')[0];
  const item = root.paths[base];
  const get = item && item.get;
  const r200 = get && get.responses && get.responses['200'];
  if (!r200) return null;
  const resp = r200.$ref ? resolveRef(root, r200.$ref) || r200 : r200;
  const media = resp && resp.content && resp.content['application/json'];
  if (!media) return null;
  return Boolean(schemaProps(root, media.schema).version);
}

function schemaIsPage(root, schema) {
  if (!schema || typeof schema !== 'object') return false;
  if (typeof schema.$ref === 'string') {
    if (schema.$ref.endsWith('/Page') || schema.$ref.endsWith('Page')) return true;
    const resolved = resolveRef(root, schema.$ref);
    if (resolved) return schemaIsPage(root, resolved);
  }
  if (Array.isArray(schema.allOf) && schema.allOf.some((s) => schemaIsPage(root, s))) return true;
  const props = schema.properties || {};
  return Boolean(props.items && props.next_page_token);
}

module.exports = function checkOperationRules(doc, opts) {
  if (!doc || typeof doc !== 'object' || !doc.paths) return [];
  const results = [];
  const mode = opts && opts.mode;

  const allowedPerms = new Set(CORE_PERMISSIONS);
  if (Array.isArray(doc['x-permissions'])) {
    for (const p of doc['x-permissions']) allowedPerms.add(p);
  }

  const seenOpIds = new Set();

  for (const [pathKey, pathItem] of Object.entries(doc.paths)) {
    if (!pathItem || typeof pathItem !== 'object') continue;

    for (const method of HTTP_METHODS) {
      const op = pathItem[method];
      if (!op || typeof op !== 'object') continue;
      const opPath = ['paths', pathKey, method];

      if (mode === 'operation-id') {
        const id = op.operationId;
        if (!id || typeof id !== 'string') {
          results.push({ message: `Operation ${method.toUpperCase()} ${pathKey} is missing operationId`, path: opPath });
        } else {
          if (!CAMEL_RE.test(id)) {
            results.push({ message: `operationId "${id}" must be camelCase`, path: [...opPath, 'operationId'] });
          }
          if (seenOpIds.has(id)) {
            results.push({ message: `Duplicate operationId "${id}"`, path: [...opPath, 'operationId'] });
          }
          seenOpIds.add(id);
        }
        continue;
      }

      if (mode === 'permission') {
        if (op['x-protocol'] === 'scim' || pathItem['x-protocol'] === 'scim') continue;
        const isPublic = op['x-public'] === true;
        const perm = op['x-permission'];
        if (!isPublic && !perm) {
          results.push({
            message: `Operation ${method.toUpperCase()} ${pathKey} must declare x-permission or x-public: true`,
            path: opPath,
          });
        } else if (perm) {
          const list = Array.isArray(perm) ? perm : [perm];
          for (const p of list) {
            if (p !== 'authenticated' && !PERM_RE.test(p)) {
              results.push({
                message: `Invalid permission format "${p}" (expected "resource:action" or "authenticated")`,
                path: [...opPath, 'x-permission'],
              });
            } else if (!allowedPerms.has(p)) {
              results.push({
                message: `Permission "${p}" is not declared in the core or module x-permissions catalog`,
                path: [...opPath, 'x-permission'],
              });
            }
          }
        }
        continue;
      }

      if (isExempt(pathItem, op)) continue;

      if (mode === 'problem') {
        const responses = op.responses || {};
        for (const [code, respObj] of Object.entries(responses)) {
          if (!/^[45]\d\d$/.test(code) && code !== 'default') continue;
          const resp = respObj && respObj.$ref ? resolveRef(doc, respObj.$ref) || respObj : respObj;
          const content = resp && resp.content;
          const prob = content && content['application/problem+json'];
          if (!prob || !schemaReferencesProblem(prob.schema)) {
            results.push({
              message: `Error response ${code} on ${method.toUpperCase()} ${pathKey} must return application/problem+json referencing Problem`,
              path: [...opPath, 'responses', code],
            });
          }
        }
        continue;
      }

      if (mode === 'patch-merge') {
        if (method !== 'patch') continue;
        const rb = op.requestBody && op.requestBody.$ref ? resolveRef(doc, op.requestBody.$ref) : op.requestBody;
        const content = (rb && rb.content) || {};
        const mediaTypes = Object.keys(content);
        if (!mediaTypes.includes('application/merge-patch+json') || mediaTypes.includes('application/json')) {
          results.push({
            message: `PATCH ${pathKey} must accept application/merge-patch+json only`,
            path: [...opPath, 'requestBody'],
          });
        }
        continue;
      }

      if (mode === 'if-match') {
        const isCustomPost = method === 'post' && pathKey.includes(':');
        const mutatesExisting =
          method === 'patch' || method === 'put' || method === 'delete' || isCustomPost;
        if (!mutatesExisting) continue;
        // Collection-level custom methods (/settings:testEmail, /sessions:revokeOthers) act on no single object.
        if (isCustomPost && !/\}:[^/]+$/.test(pathKey)) continue;
        // The object is versioned when the GET of its resource path returns a `version`; objects without one
        // (sessions, tokens, mappings) have no ETag to match. No escape flag: the schema decides.
        const versioned = resourceVersioned(doc, pathKey);
        if (versioned === false || (versioned === null && method !== 'patch')) continue;

        const params = collectParams(doc, pathItem, op);
        const hasIfMatch = params.some(
          (p) => p && p.in === 'header' && typeof p.name === 'string' && p.name.toLowerCase() === 'if-match'
        );
        const responses = op.responses || {};
        if (!hasIfMatch) {
          results.push({
            message: `${method.toUpperCase()} ${pathKey} mutates an existing resource and must declare If-Match header parameter`,
            path: opPath,
          });
        }
        if (!responses['412'] || !responses['428']) {
          results.push({
            message: `${method.toUpperCase()} ${pathKey} must declare 412 and 428 responses for If-Match`,
            path: [...opPath, 'responses'],
          });
        }
        continue;
      }

      if (mode === 'create-location') {
        if (method !== 'post') continue;
        const responses = op.responses || {};
        for (const status of ['201', '202']) {
          if (!responses[status]) continue;
          if (status === '202' && op['x-no-location'] === true) continue; // spec-mandated bare 202 (AUTH-09, email change)
          const resp = responses[status].$ref ? resolveRef(doc, responses[status].$ref) || responses[status] : responses[status];
          if (!hasHeader(doc, resp && resp.headers, 'Location')) {
            results.push({
              message: `POST ${pathKey} returning ${status} must include Location header`,
              path: [...opPath, 'responses', status],
            });
          }
        }
        continue;
      }

      if (mode === 'list-pagination') {
        if (method !== 'get') continue;
        if (pathKey.includes(':') || /\}$/.test(pathKey)) continue;
        const resp200 = op.responses && op.responses['200'];
        if (!resp200) continue;
        const resolved = resp200.$ref ? resolveRef(doc, resp200.$ref) || resp200 : resp200;
        const jsonMedia = resolved && resolved.content && resolved.content['application/json'];
        if (!jsonMedia) continue;
        // A list is a collection GET whose body carries an `items` array; single-object GETs are not lists.
        const isList = schemaHasItems(doc, jsonMedia.schema) || (jsonMedia.schema && jsonMedia.schema.type === 'array') || /^list[A-Z]/.test(op.operationId || '');
        if (!isList) continue;

        const params = collectParams(doc, pathItem, op);
        const hasPageSize = params.some((p) => p && p.in === 'query' && p.name === 'page_size');
        const hasPageToken = params.some((p) => p && p.in === 'query' && p.name === 'page_token');
        if (!hasPageSize || !hasPageToken) {
          results.push({
            message: `List endpoint GET ${pathKey} must declare page_size and page_token query parameters`,
            path: opPath,
          });
        }
        if (!schemaIsPage(doc, jsonMedia.schema)) {
          results.push({
            message: `List endpoint GET ${pathKey} must return a Page schema (items + next_page_token)`,
            path: [...opPath, 'responses', '200'],
          });
        }
      }
    }
  }

  return results;
};
