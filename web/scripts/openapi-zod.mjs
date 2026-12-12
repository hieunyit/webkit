// Bộ chuyển OpenAPI 3.1 -> zod v4 (spec §5 #31: form kiểm tra bằng zod sinh từ OpenAPI). Dùng bởi gen-api.mjs.
// Tự viết thay vì dùng generator ngoài: openapi-zod-client chỉ sinh zod v3 và đã ngừng bảo trì; orval kéo theo
// cây phụ thuộc lớn và sinh zod theo từng operation (không theo components), không có strictObject. Bộ chuyển này chỉ
// phủ những gì spec của webkit dùng và sinh mã tất định, tree-shake được.
//
// Đầu ra (mỗi schema một `export const`, bọc IIFE `/* @__PURE__ */` để bundler bỏ được schema không dùng):
// - `XSchema` cho mỗi components.schemas.X (đủ trường, kể cả readOnly — dùng để đọc phản hồi);
// - `XInputSchema` = XSchema bỏ các trường readOnly (phía request), khi X là object có trường readOnly;
// - `<OperationId>BodySchema` cho requestBody JSON khai báo inline (bỏ trường readOnly); body là $ref thì dùng XSchema.
// $ref sang file khác (vd module -> ../../../api/core.openapi.yaml#/components/schemas/Id) được chép vào file
// dưới tên `<Tệp><X>Schema` (không export) để file sinh ra tự đủ.
import { readFileSync } from 'node:fs';
import { dirname, resolve, basename } from 'node:path';
import YAML from 'yaml';

const JSON_TYPES = ['application/json', 'application/merge-patch+json'];
const IDENT = /^[A-Za-z_$][A-Za-z0-9_$]*$/;

const pascal = (s) => s.replace(/(^|[^A-Za-z0-9])([A-Za-z0-9])/g, (_, __, c) => c.toUpperCase());
const key = (k) => (IDENT.test(k) ? k : lit(k));
const lit = (v) =>
  typeof v === 'string' ? `'${JSON.stringify(v).slice(1, -1).replace(/\\"/g, '"').replace(/'/g, "\\'")}'` : JSON.stringify(v);

/**
 * @param {string} specPath
 * @returns {string} mã TypeScript
 */
export function openapiToZod(specPath) {
  const docs = new Map();
  const load = (file) => {
    if (!docs.has(file)) docs.set(file, YAML.parse(readFileSync(file, 'utf8')));
    return docs.get(file);
  };
  const mainFile = resolve(specPath);
  const main = load(mainFile);

  /** Định danh một component: file + tên. */
  const nodeId = (file, name) => `${file}#${name}`;
  const varName = (file, name) =>
    file === mainFile ? `${name}Schema` : `${pascal(basename(file).replace(/\.openapi\.ya?ml$/, ''))}${name}Schema`;

  /** Giải $ref -> {file, name} (chỉ hỗ trợ #/components/schemas/...). */
  const parseRef = (ref, file) => {
    const [path, frag] = ref.split('#');
    const m = /^\/components\/schemas\/([^/]+)$/.exec(frag ?? '');
    if (!m) throw new Error(`openapi-zod: $ref không hỗ trợ: ${ref} (${file})`);
    return { file: path ? resolve(dirname(file), path) : file, name: m[1] };
  };
  const getComponent = (file, name) => {
    const s = load(file).components?.schemas?.[name];
    if (!s) throw new Error(`openapi-zod: không thấy ${name} trong ${file}`);
    return s;
  };

  /** Schema (sau khi giải $ref) có phải ZodObject thuần không (để dùng .extend/.omit). */
  const isPlainObject = (s, file, seen = new Set()) => {
    if (s.$ref) {
      const r = parseRef(s.$ref, file);
      const id = nodeId(r.file, r.name);
      if (seen.has(id)) return false;
      seen.add(id);
      return isPlainObject(getComponent(r.file, r.name), r.file, seen);
    }
    if (s.allOf) return s.allOf.length > 0 && s.allOf.every((m) => isPlainObject(m, file, seen));
    const t = Array.isArray(s.type) ? s.type : [s.type];
    return t.length === 1 && t[0] === 'object' && !!s.properties && !s.nullable && !s.oneOf && !s.anyOf;
  };

  // ---- thu thập component cần sinh (kể cả component ở file khác được $ref tới) theo thứ tự phụ thuộc ----
  const order = [];
  const state = new Map(); // id -> 'visiting' | 'done'
  const collectRefs = (s, file, out) => {
    if (Array.isArray(s)) return s.forEach((x) => collectRefs(x, file, out));
    if (!s || typeof s !== 'object') return;
    if (typeof s.$ref === 'string') out.push(parseRef(s.$ref, file));
    for (const [k, v] of Object.entries(s)) {
      if (k === 'example' || k === 'examples' || k === 'enum' || k === 'const' || k === 'default') continue;
      if (k === 'properties') Object.values(v).forEach((p) => collectRefs(p, file, out));
      else collectRefs(v, file, out);
    }
  };
  const visit = (file, name) => {
    const id = nodeId(file, name);
    if (state.has(id)) return;
    state.set(id, 'visiting');
    const deps = [];
    collectRefs(getComponent(file, name), file, deps);
    for (const d of deps) visit(d.file, d.name);
    state.set(id, 'done');
    order.push({ file, name });
  };
  for (const name of Object.keys(main.components?.schemas ?? {})) visit(mainFile, name);

  const bodies = [];
  for (const [path, item] of Object.entries(main.paths ?? {})) {
    for (const [method, op] of Object.entries(item ?? {})) {
      const content = op?.requestBody?.content;
      if (!content || !op.operationId) continue;
      const ct = JSON_TYPES.find((c) => content[c]?.schema);
      if (!ct) continue;
      const schema = content[ct].schema;
      if (schema.$ref) continue;
      // Body rỗng (`{type: object, additionalProperties: false}`) không cần form.
      if (!schema.properties && schema.additionalProperties === false) continue;
      const deps = [];
      collectRefs(schema, mainFile, deps);
      for (const d of deps) visit(d.file, d.name);
      bodies.push({ name: `${pascal(op.operationId)}BodySchema`, schema, where: `${method.toUpperCase()} ${path}` });
    }
  }

  // ---- sinh mã ----
  const emitted = new Set();
  const ind = (n) => '  '.repeat(n);

  /**
   * @param {any} s
   * @param {string} file
   * @param {number} depth
   * @param {boolean} request bỏ trường readOnly
   */
  const gen = (s, file, depth, request) => {
    if (s === true || s === undefined || (s && Object.keys(s).length === 0)) return 'z.unknown()';
    if (s.$ref) {
      const r = parseRef(s.$ref, file);
      const v = varName(r.file, r.name);
      return emitted.has(nodeId(r.file, r.name)) ? v : `z.lazy(() => ${v})`;
    }
    let nullable = s.nullable === true;
    const wrap = (expr) => (nullable ? `${expr}.nullable()` : expr);

    if (s.allOf) {
      const members = s.allOf;
      if (members.length === 1) return wrap(gen(members[0], file, depth, request));
      if (isPlainObject(s, file)) {
        let expr = gen(members[0], file, depth, request);
        for (const m of members.slice(1)) {
          expr += m.$ref ? `.extend(${gen(m, file, depth, request)}.shape)` : `.extend(${shape(m, file, depth, request)})`;
        }
        return wrap(expr);
      }
      return wrap(members.map((m) => gen(m, file, depth, request)).reduce((a, b) => `z.intersection(${a}, ${b})`));
    }
    const alts = s.oneOf ?? s.anyOf;
    if (alts) {
      const nonNull = alts.filter((a) => !(a.type === 'null' || (Array.isArray(a.enum) && a.enum.length === 1 && a.enum[0] === null)));
      if (nonNull.length !== alts.length) nullable = true;
      const parts = nonNull.map((a) => gen(a, file, depth + 1, request));
      return wrap(parts.length === 1 ? parts[0] : `z.union([${parts.join(', ')}])`);
    }
    if ('const' in s) return wrap(`z.literal(${lit(s.const)})`);

    let types = Array.isArray(s.type) ? [...s.type] : s.type ? [s.type] : [];
    if (types.includes('null')) {
      nullable = true;
      types = types.filter((t) => t !== 'null');
    }
    if (Array.isArray(s.enum)) {
      const vals = s.enum.filter((v) => v !== null);
      if (vals.length !== s.enum.length) nullable = true;
      if (vals.length > 0 && vals.every((v) => typeof v === 'string')) return wrap(`z.enum([${vals.map(lit).join(', ')}])`);
      const ls = vals.map((v) => `z.literal(${lit(v)})`);
      return wrap(ls.length === 1 ? ls[0] : `z.union([${ls.join(', ')}])`);
    }
    if (types.length === 0) {
      if (s.properties || s.additionalProperties !== undefined) types = ['object'];
      else if (s.items) types = ['array'];
      else return 'z.unknown()';
    }
    if (types.length > 1) {
      return wrap(`z.union([${types.map((t) => gen({ ...s, type: t, nullable: false }, file, depth + 1, request)).join(', ')}])`);
    }
    const t = types[0];
    switch (t) {
      case 'string': {
        let e;
        switch (s.format) {
          case 'email':
            e = 'z.email()';
            break;
          case 'uuid':
            e = 'z.uuid()';
            break;
          case 'date-time':
            e = 'z.iso.datetime({ offset: true })';
            break;
          case 'date':
            e = 'z.iso.date()';
            break;
          case 'uri':
          case 'url':
            e = 'z.url()';
            break;
          default:
            e = 'z.string()';
        }
        if (s.minLength !== undefined) e += `.min(${s.minLength})`;
        if (s.maxLength !== undefined) e += `.max(${s.maxLength})`;
        if (s.pattern !== undefined) e += `.regex(new RegExp(${lit(s.pattern)}))`;
        return wrap(e);
      }
      case 'integer':
      case 'number': {
        let e = t === 'integer' ? 'z.int()' : 'z.number()';
        if (typeof s.minimum === 'number') e += `.min(${s.minimum})`;
        if (typeof s.exclusiveMinimum === 'number') e += `.gt(${s.exclusiveMinimum})`;
        if (typeof s.maximum === 'number') e += `.max(${s.maximum})`;
        if (typeof s.exclusiveMaximum === 'number') e += `.lt(${s.exclusiveMaximum})`;
        return wrap(e);
      }
      case 'boolean':
        return wrap('z.boolean()');
      case 'array': {
        let e = `z.array(${gen(s.items, file, depth, request)})`;
        if (s.minItems !== undefined) e += `.min(${s.minItems})`;
        if (s.maxItems !== undefined) e += `.max(${s.maxItems})`;
        if (s.uniqueItems) e += '.refine((a) => new Set(a).size === a.length)';
        return wrap(e);
      }
      case 'object': {
        const ap = s.additionalProperties;
        let e;
        if (!s.properties || Object.keys(s.properties).length === 0) {
          if (ap === false) e = 'z.strictObject({})';
          else {
            const k = s.propertyNames ? gen({ type: 'string', ...s.propertyNames }, file, depth, request) : 'z.string()';
            e = `z.record(${k}, ${ap && ap !== true ? gen(ap, file, depth, request) : 'z.unknown()'})`;
          }
        } else {
          const sh = shape(s, file, depth, request);
          if (ap === false) e = `z.strictObject(${sh})`;
          else if (ap === true) e = `z.looseObject(${sh})`;
          else if (ap && typeof ap === 'object') e = `z.object(${sh}).catchall(${gen(ap, file, depth, request)})`;
          else e = `z.object(${sh})`;
        }
        if (s.minProperties !== undefined) e += `.refine((o) => Object.keys(o).length >= ${s.minProperties})`;
        if (s.maxProperties !== undefined) e += `.refine((o) => Object.keys(o).length <= ${s.maxProperties})`;
        return wrap(e);
      }
      case 'null':
        return 'z.null()';
      default:
        throw new Error(`openapi-zod: type không hỗ trợ: ${t}`);
    }
  };

  /** `{ a: ..., b: ... }` của một object schema (trường không required -> .optional()). */
  const shape = (s, file, depth, request) => {
    const req = new Set(s.required ?? []);
    const entries = Object.entries(s.properties ?? {}).filter(([, p]) => !(request && p.readOnly));
    if (entries.length === 0) return '{}';
    const lines = entries.map(([k, p]) => {
      const e = gen(p, file, depth + 1, request);
      return `${ind(depth + 1)}${key(k)}: ${req.has(k) ? e : `${e}.optional()`},`;
    });
    return `{\n${lines.join('\n')}\n${ind(depth)}}`;
  };

  const out = [
    `// Sinh tự động bởi web/scripts/gen-api.mjs từ ${basename(specPath)}. KHÔNG sửa tay: chạy \`npm run gen:api\`.`,
    '// zod v4, mỗi schema một export (bọc /* @__PURE__ */ để tree-shake). Chỉ form nên import file này.',
    "import { z } from 'zod';",
    '',
  ];
  const decl = (name, expr, exported, comment) => {
    if (comment) out.push(`/** ${comment} */`);
    out.push(`${exported ? 'export ' : ''}const ${name} = /* @__PURE__ */ (() =>\n  ${expr.replace(/\n/g, '\n  ')})();`, '');
  };
  for (const { file, name } of order) {
    const s = getComponent(file, name);
    const local = file === mainFile;
    decl(varName(file, name), gen(s, file, 0, false), local, local ? undefined : `${name} từ ${basename(file)}`);
    emitted.add(nodeId(file, name));
    if (local && isPlainObject(s, file) && !s.allOf) {
      const ro = Object.entries(s.properties).filter(([, p]) => p.readOnly).map(([k]) => k);
      if (ro.length > 0 && ro.length < Object.keys(s.properties).length) {
        decl(
          `${name}InputSchema`,
          `${name}Schema.omit({\n${ro.map((k) => `  ${key(k)}: true,`).join('\n')}\n})`,
          true,
          `${name} phía request (bỏ trường readOnly).`,
        );
      }
    }
  }
  for (const b of bodies) decl(b.name, gen(b.schema, mainFile, 0, true), true, `Body của ${b.where}.`);
  return out.join('\n').replace(/\n+$/, '\n');
}
