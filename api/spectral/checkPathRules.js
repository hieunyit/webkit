const HTTP_METHODS = ['get', 'post', 'put', 'patch', 'delete', 'options', 'head'];
const VERB_PREFIX_RE = /^(get|list|create|add|update|edit|delete|remove|set|fetch|find)-/;
const KEBAB_RE = /^[a-z][a-z0-9-]*$/;
const PARAM_RE = /^\{[a-z][a-z0-9_]*\}$/;
const CAMEL_VERB_RE = /^[a-z][a-zA-Z0-9]*$/;

function hasProtocolException(pathItem) {
  if (!pathItem || typeof pathItem !== 'object') return false;
  if (pathItem['x-browser-flow'] === true || pathItem['x-protocol'] === 'scim' || pathItem['x-root-path'] === true) {
    return true;
  }
  return HTTP_METHODS.some((m) => {
    const op = pathItem[m];
    return op && (op['x-browser-flow'] === true || op['x-protocol'] === 'scim' || op['x-root-path'] === true);
  });
}

module.exports = function checkPathRules(paths, opts) {
  if (!paths || typeof paths !== 'object') return [];
  const results = [];
  const mode = opts && opts.mode;

  for (const [pathKey, pathItem] of Object.entries(paths)) {
    if (!pathItem || typeof pathItem !== 'object') continue;

    if (mode === 'protocol-exception') {
      const checkEx = (obj, subPath) => {
        if (obj['x-browser-flow'] === true && !pathKey.startsWith('/auth/sso/')) {
          results.push({
            message: `x-browser-flow is only permitted under /auth/sso/ (got ${pathKey})`,
            path: subPath,
          });
        }
        if (obj['x-protocol'] !== undefined) {
          if (obj['x-protocol'] !== 'scim') {
            results.push({
              message: `Unsupported x-protocol "${obj['x-protocol']}"; only "scim" is allowed`,
              path: subPath,
            });
          } else if (!pathKey.startsWith('/scim/v2/')) {
            results.push({
              message: `x-protocol: scim is only permitted under /scim/v2/ (got ${pathKey})`,
              path: subPath,
            });
          }
        }
      };
      checkEx(pathItem, ['paths', pathKey]);
      for (const m of HTTP_METHODS) {
        if (pathItem[m]) checkEx(pathItem[m], ['paths', pathKey, m]);
      }
      continue;
    }

    if (mode === 'no-delete-history') {
      const hasHistory =
        pathItem['x-has-history'] === true ||
        (() => {
          const idx = pathKey.lastIndexOf('/{');
          if (idx > 0) {
            const parent = paths[pathKey.slice(0, idx)];
            return parent && parent['x-has-history'] === true;
          }
          return false;
        })();
      if (hasHistory && pathItem.delete) {
        results.push({
          message: `Resource with x-has-history: true must not expose DELETE (${pathKey}); use a custom method (:disable, :archive, :retire)`,
          path: ['paths', pathKey, 'delete'],
        });
      }
      continue;
    }

    if (hasProtocolException(pathItem)) continue;

    if (mode === 'kebab-plural') {
      if (pathKey.length > 1 && pathKey.endsWith('/')) {
        results.push({
          message: `Path "${pathKey}" must not have a trailing slash`,
          path: ['paths', pathKey],
        });
      }
      const segments = pathKey.replace(/^\//, '').split('/');
      for (let i = 0; i < segments.length; i++) {
        const raw = segments[i];
        if (!raw) continue;
        const colonIdx = raw.indexOf(':');
        let base = raw;
        if (colonIdx !== -1) {
          if (i !== segments.length - 1) {
            results.push({
              message: `Custom method ":" verb may only appear on the last segment in "${pathKey}"`,
              path: ['paths', pathKey],
            });
          }
          base = raw.slice(0, colonIdx);
          const verb = raw.slice(colonIdx + 1);
          if (!CAMEL_VERB_RE.test(verb)) {
            results.push({
              message: `Custom method verb ":${verb}" in "${pathKey}" must be camelCase`,
              path: ['paths', pathKey],
            });
          }
        }
        if (base.startsWith('{') && base.endsWith('}')) {
          if (!PARAM_RE.test(base)) {
            results.push({
              message: `Path parameter "${base}" in "${pathKey}" must be snake_case`,
              path: ['paths', pathKey],
            });
          }
        } else {
          if (!KEBAB_RE.test(base)) {
            results.push({
              message: `Path segment "${base}" in "${pathKey}" must be lowercase kebab-case`,
              path: ['paths', pathKey],
            });
          } else if (VERB_PREFIX_RE.test(base)) {
            results.push({
              message: `Path segment "${base}" in "${pathKey}" looks like a verb; use nouns and custom methods (:verb)`,
              path: ['paths', pathKey],
            });
          }
        }
      }
      continue;
    }

    if (mode === 'depth') {
      const segments = pathKey.replace(/^\//, '').split('/').filter(Boolean);
      const paramCount = segments.filter((s) => s.startsWith('{')).length;
      if (paramCount > 2 || segments.length > 4) {
        results.push({
          message: `Path "${pathKey}" exceeds maximum nesting depth of 2 levels`,
          path: ['paths', pathKey],
        });
      }
    }
  }

  return results;
};
