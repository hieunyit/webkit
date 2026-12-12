// wk-deprecated-sunset (spec 11 "Ngừng hỗ trợ", 3.3 Deprecation/Sunset): an operation marked deprecated: true
// declares when it was deprecated (x-deprecated-at, YYYY-MM-DD) and when it goes away (x-sunset, YYYY-MM-DD), the
// sunset at least 6 months after the deprecation (v1 runs at least 6 months next to its replacement). The server
// turns them into the Deprecation (RFC 9745) and Sunset (RFC 8594) headers; x-replaced-by (an operationId of the
// same document, or a URI) becomes Link rel="successor-version". x-sunset without deprecated: true is an error.
const HTTP_METHODS = ['get', 'post', 'put', 'patch', 'delete'];
const DATE_RE = /^(\d{4})-(\d{2})-(\d{2})(?:T.*)?$/;
const MIN_MONTHS = 6;

function parseDate(v) {
  if (v instanceof Date) return Number.isNaN(v.getTime()) ? null : v;
  if (typeof v !== 'string') return null;
  const m = DATE_RE.exec(v.trim());
  if (!m) return null;
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])));
  return d.getUTCMonth() === Number(m[2]) - 1 ? d : null;
}

function addMonths(d, n) {
  const r = new Date(d.getTime());
  r.setUTCMonth(r.getUTCMonth() + n);
  return r;
}

module.exports = function checkDeprecation(doc) {
  if (!doc || typeof doc !== 'object' || !doc.paths) return [];
  const results = [];
  const ids = new Set();
  for (const item of Object.values(doc.paths)) {
    for (const m of HTTP_METHODS) if (item && item[m] && item[m].operationId) ids.add(item[m].operationId);
  }
  for (const [pathKey, item] of Object.entries(doc.paths)) {
    if (!item || typeof item !== 'object') continue;
    for (const method of HTTP_METHODS) {
      const op = item[method];
      if (!op || typeof op !== 'object') continue;
      const at = (k, message) => results.push({ message, path: ['paths', pathKey, method, ...(k ? [k] : [])] });
      const name = `${method.toUpperCase()} ${pathKey}`;
      if (op.deprecated !== true) {
        if (op['x-sunset'] !== undefined) at('x-sunset', `${name}: x-sunset requires deprecated: true`);
        continue;
      }
      const since = parseDate(op['x-deprecated-at']);
      const sunset = parseDate(op['x-sunset']);
      if (!since) at('x-deprecated-at', `${name} is deprecated: declare x-deprecated-at (YYYY-MM-DD, sent as the Deprecation header)`);
      if (!sunset) at('x-sunset', `${name} is deprecated: declare x-sunset (YYYY-MM-DD, sent as the Sunset header)`);
      if (since && sunset && sunset < addMonths(since, MIN_MONTHS)) {
        at('x-sunset', `${name}: x-sunset must be at least ${MIN_MONTHS} months after x-deprecated-at (spec 11)`);
      }
      const rb = op['x-replaced-by'];
      if (rb !== undefined) {
        if (typeof rb !== 'string' || rb.trim() === '') at('x-replaced-by', `${name}: x-replaced-by must be an operationId or a URI`);
        else if (!rb.includes('/') && !ids.has(rb)) at('x-replaced-by', `${name}: x-replaced-by "${rb}" is not an operationId of this document`);
      }
    }
  }
  return results;
};
