import test from 'node:test';
import assert from 'node:assert/strict';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const checkPathRules = require('./checkPathRules.js');
const checkOperationRules = require('./checkOperationRules.js');
const checkSchemaRules = require('./checkSchemaRules.js');

test('wk-path-kebab-plural rejects camelCase, verb segments, and trailing slash', () => {
  const res = checkPathRules(
    {
      '/roleBinding/': { get: {} },
      '/get-users': { get: {} },
      '/users/{user_id}:Disable': { post: {} },
      '/role-bindings': { get: {} },
      '/users/{user_id}:disable': { post: {} },
    },
    { mode: 'kebab-plural' }
  );
  assert.ok(res.some((r) => r.message.includes('trailing slash')));
  assert.ok(res.some((r) => r.message.includes('kebab-case')));
  assert.ok(res.some((r) => r.message.includes('looks like a verb')));
  assert.ok(res.some((r) => r.message.includes('camelCase')));
  assert.equal(res.filter((r) => r.path.includes('/role-bindings')).length, 0);
  assert.equal(res.filter((r) => r.path.includes('/users/{user_id}:disable')).length, 0);
});

test('wk-path-depth rejects 3+ levels of nesting', () => {
  const res = checkPathRules(
    {
      '/groups/{group_id}/members/{user_id}': { get: {} },
      '/orgs/{org_id}/teams/{team_id}/members/{user_id}': { get: {} },
    },
    { mode: 'depth' }
  );
  assert.equal(res.length, 1);
  assert.match(res[0].message, /exceeds maximum nesting depth/);
});

test('wk-no-delete-history rejects DELETE on x-has-history resources', () => {
  const res = checkPathRules(
    {
      '/users': { 'x-has-history': true, get: {} },
      '/users/{user_id}': { delete: {} },
    },
    { mode: 'no-delete-history' }
  );
  assert.equal(res.length, 1);
  assert.match(res[0].message, /must not expose DELETE/);
});

test('wk-protocol-exception restricts x-browser-flow and x-protocol scim paths', () => {
  const res = checkPathRules(
    {
      '/users': { get: { 'x-browser-flow': true } },
      '/other': { get: { 'x-protocol': 'scim' } },
      '/auth/sso/{provider_id}/authorize': { get: { 'x-browser-flow': true } },
      '/scim/v2/Users': { get: { 'x-protocol': 'scim' } },
    },
    { mode: 'protocol-exception' }
  );
  assert.equal(res.length, 2);
});

test('wk-permission, wk-operation-id, wk-list-pagination, wk-problem, wk-patch-merge, wk-if-match, wk-create-location', () => {
  const badDoc = {
    'x-permissions': ['item:read'],
    paths: {
      '/items': {
        get: {
          operationId: 'items_list',
          responses: {
            '200': { content: { 'application/json': { schema: { type: 'array', items: {} } } } },
            '401': { content: { 'application/json': { schema: { type: 'object' } } } },
          },
        },
        post: {
          operationId: 'items_list',
          'x-permission': 'unknown:perm',
          responses: { '201': { description: 'created' } },
        },
      },
      '/items/{item_id}': {
        patch: {
          operationId: 'patchItem',
          'x-permission': 'item:read',
          requestBody: { content: { 'application/json': { schema: { type: 'object' } } } },
          responses: { '200': { description: 'ok' } },
        },
      },
    },
  };

  assert.equal(checkOperationRules(badDoc, { mode: 'permission' }).length, 2);
  assert.equal(checkOperationRules(badDoc, { mode: 'operation-id' }).length, 3);
  assert.equal(checkOperationRules(badDoc, { mode: 'list-pagination' }).length, 2);
  assert.equal(checkOperationRules(badDoc, { mode: 'problem' }).length, 1);
  assert.equal(checkOperationRules(badDoc, { mode: 'patch-merge' }).length, 1);
  assert.equal(checkOperationRules(badDoc, { mode: 'if-match' }).length, 2);
  assert.equal(checkOperationRules(badDoc, { mode: 'create-location' }).length, 1);
});

test('wk-snake-case, wk-timestamp-suffix, wk-boolean-prefix, wk-enum-snake, wk-readonly, wk-error-code-prefix', () => {
  const badDoc = {
    'x-module': 'inventory',
    'x-error-codes': ['inventory.ok_code', 'bad_prefix'],
    components: {
      schemas: {
        Item: {
          type: 'object',
          properties: {
            id: { type: 'string', format: 'uuid' },
            ownerUserId: { type: 'string' },
            created_at: { type: 'string' },
            start_time: { type: 'string', format: 'date-time' },
            active: { type: ['boolean', 'null'] },
            state: { type: 'string', enum: ['ACTIVE', 'ok_state'] },
          },
        },
      },
    },
  };

  assert.equal(checkSchemaRules(badDoc, { mode: 'snake-case' }).length, 1);
  assert.equal(checkSchemaRules(badDoc, { mode: 'timestamp-suffix' }).length, 2);
  assert.equal(checkSchemaRules(badDoc, { mode: 'boolean-prefix' }).length, 2);
  assert.equal(checkSchemaRules(badDoc, { mode: 'enum-snake' }).length, 1);
  assert.equal(checkSchemaRules(badDoc, { mode: 'readonly' }).length, 2);
  assert.equal(checkSchemaRules(badDoc, { mode: 'error-code-prefix' }).length, 1);
});

test('wk-boolean-prefix: x-config-keys exempts setting keys named by the spec (S1)', () => {
  const doc = {
    components: {
      schemas: {
        SettingsSession: { type: 'object', 'x-config-keys': true, properties: { mfa_required: { type: 'boolean' } } },
        Plain: { type: 'object', properties: { enabled: { type: 'boolean' } } },
        Nullable: { type: 'object', 'x-config-keys': true, properties: { enabled: { type: ['boolean', 'null'] } } },
      },
    },
  };
  const res = checkSchemaRules(doc, { mode: 'boolean-prefix' });
  // Plain.enabled (no prefix) and Nullable.enabled (nullable is never exempt).
  assert.equal(res.length, 2);
  assert.ok(res.every((r) => !r.path.includes('SettingsSession')));
});

test('wk-if-match: collection-level bulk methods on versioned objects must carry versions (M3, A54)', () => {
  const okResponses = { '200': { description: 'ok' }, '428': { description: 'precondition required' } };
  const doc = {
    paths: {
      '/items/{item_id}': {
        get: {
          responses: {
            '200': { content: { 'application/json': { schema: { type: 'object', properties: { version: { type: 'integer' } } } } } },
          },
        },
      },
      // Bare ids, no 428: two findings.
      '/items:batchDisable': {
        post: {
          'x-batch-mode': 'all_or_nothing',
          requestBody: { content: { 'application/json': { schema: { type: 'object', properties: { ids: { type: 'array' } } } } } },
          responses: { '200': { description: 'ok' } },
        },
      },
      // filter without x-batch-mode is still a bulk method: one finding (body).
      '/items:batchEnable': {
        post: {
          requestBody: { content: { 'application/json': { schema: { type: 'object', properties: { filter: { type: 'object' } } } } } },
          responses: okResponses,
        },
      },
      // items[] whose entries require version: ok.
      '/items:batchArchive': {
        post: {
          'x-batch-mode': 'all_or_nothing',
          requestBody: {
            content: {
              'application/json': {
                schema: {
                  type: 'object',
                  properties: {
                    items: { type: 'array', items: { type: 'object', required: ['id', 'version'], properties: { id: {}, version: {} } } },
                  },
                },
              },
            },
          },
          responses: okResponses,
        },
      },
      // Core BatchItems by reference (module spec): ok.
      '/items:batchDelete': {
        post: {
          'x-batch-mode': 'all_or_nothing',
          requestBody: {
            content: {
              'application/json': {
                schema: { type: 'object', properties: { items: { $ref: '../../../api/core.openapi.yaml#/components/schemas/BatchItems' } } },
              },
            },
          },
          responses: okResponses,
        },
      },
      // items without version: one finding.
      '/items:batchTag': {
        post: {
          'x-batch-mode': 'per_item',
          requestBody: {
            content: { 'application/json': { schema: { type: 'object', properties: { items: { type: 'array', items: { type: 'object' } } } } } },
          },
          responses: okResponses,
        },
      },
      // Creation-only bulk method: exempt.
      '/items:batchImport': {
        post: {
          'x-batch-mode': 'all_or_nothing',
          'x-batch-creates': true,
          requestBody: { content: { 'application/json': { schema: { type: 'object', properties: { ids: { type: 'array' } } } } } },
          responses: { '200': { description: 'ok' } },
        },
      },
      // Parent If-Match header instead of items, missing 412: one finding.
      '/items:batchRemove': {
        post: {
          'x-batch-mode': 'all_or_nothing',
          parameters: [{ name: 'If-Match', in: 'header' }],
          requestBody: { content: { 'application/json': { schema: { type: 'object', properties: { ids: { type: 'array' } } } } } },
          responses: okResponses,
        },
      },
      // Not a bulk method (no x-batch-mode, no ids/filter): ignored.
      '/items:testEmail': { post: { responses: { '204': { description: 'ok' } } } },
      // Unversioned collection: ignored.
      '/sessions/{session_id}': { get: { responses: { '200': { content: { 'application/json': { schema: { type: 'object' } } } } } } },
      '/sessions:batchRevoke': {
        post: {
          'x-batch-mode': 'all_or_nothing',
          requestBody: { content: { 'application/json': { schema: { type: 'object', properties: { ids: { type: 'array' } } } } } },
          responses: { '200': { description: 'ok' } },
        },
      },
    },
  };
  const res = checkOperationRules(doc, { mode: 'if-match' });
  const at = (p) => res.filter((r) => r.message.includes(`POST ${p} `));
  assert.equal(at('/items:batchDisable').length, 2);
  assert.equal(at('/items:batchEnable').length, 1);
  assert.equal(at('/items:batchArchive').length, 0);
  assert.equal(at('/items:batchDelete').length, 0);
  assert.equal(at('/items:batchTag').length, 1);
  assert.equal(at('/items:batchImport').length, 0);
  assert.equal(at('/items:batchRemove').length, 1);
  assert.match(at('/items:batchRemove')[0].message, /412 and 428/);
  assert.equal(at('/items:testEmail').length, 0);
  assert.equal(at('/sessions:batchRevoke').length, 0);
  assert.equal(res.length, 5);
});

test('wk-changelog requires a newest-first x-changelog matching info.version', () => {
  const checkChangelog = require('./checkChangelog.js');
  const ok = {
    version: '1.1.0',
    'x-changelog': [
      { version: '1.1.0', date: '2026-12-15', changes: ['Thêm include_hidden_count cho /audit-events'] },
      { version: '1.0.0', date: '2026-12-11', changes: ['Bản đầu tiên'] },
    ],
  };
  assert.deepEqual(checkChangelog(ok), []);
  assert.match(checkChangelog({ version: '1.0.0' })[0].message, /x-changelog is required/);
  const stale = { ...ok, version: '1.2.0' };
  assert.ok(checkChangelog(stale).some((r) => /must match info.version/.test(r.message)));
  const unordered = { version: '1.0.0', 'x-changelog': [ok['x-changelog'][1], ok['x-changelog'][0]] };
  const msgs = checkChangelog(unordered).map((r) => r.message).join('\n');
  assert.match(msgs, /newest first/);
  assert.match(msgs, /must not increase/);
  const bad = { version: '1.0.0', 'x-changelog': [{ version: '1.0', date: '15/12/2026', changes: [] }] };
  assert.equal(checkChangelog(bad).length, 4);
});

test('wk-deprecated-sunset: deprecated ops declare x-deprecated-at and x-sunset at least 6 months later', () => {
  const checkDeprecation = require('./checkDeprecation.js');
  const op = (extra) => ({ operationId: extra.id, responses: { '200': { description: 'ok' } }, ...extra.op });
  const doc = {
    paths: {
      '/ok': { get: op({ id: 'okOp', op: { deprecated: true, 'x-deprecated-at': '2026-12-01', 'x-sunset': '2027-06-01', 'x-replaced-by': 'newOp' } }) },
      '/new': { get: op({ id: 'newOp', op: {} }) },
      '/short': { get: op({ id: 'shortOp', op: { deprecated: true, 'x-deprecated-at': '2026-12-01', 'x-sunset': '2027-05-31' } }) },
      '/missing': { get: op({ id: 'missingOp', op: { deprecated: true } }) },
      '/stray': { get: op({ id: 'strayOp', op: { 'x-sunset': '2027-06-01' } }) },
      '/ref': { get: op({ id: 'refOp', op: { deprecated: true, 'x-deprecated-at': '2026-12-01', 'x-sunset': '2028-01-01', 'x-replaced-by': 'nopeOp' } }) },
      '/uri': { get: op({ id: 'uriOp', op: { deprecated: true, 'x-deprecated-at': '2026-12-01', 'x-sunset': '2028-01-01', 'x-replaced-by': '/api/v2/things' } }) },
    },
  };
  const res = checkDeprecation(doc);
  const at = (p) => res.filter((r) => r.path[1] === p).length;
  assert.equal(at('/ok'), 0);
  assert.equal(at('/uri'), 0);
  assert.equal(at('/short'), 1);
  assert.equal(at('/missing'), 2);
  assert.equal(at('/stray'), 1);
  assert.equal(at('/ref'), 1);
  assert.equal(res.length, 5);
});

test('wk-permission: x-csv-permission must be in the x-permissions catalog (O1)', () => {
  const doc = (csv) => ({
    'x-permissions': ['audit:read', 'audit:export'],
    paths: { '/audit-events': { get: { operationId: 'listAuditEvents', 'x-permission': 'audit:read', 'x-csv-permission': csv, responses: {} } } },
  });
  assert.equal(checkOperationRules(doc('audit:export'), { mode: 'permission' }).length, 0);
  assert.equal(checkOperationRules(doc('audit:dump'), { mode: 'permission' }).length, 1);
});

test('wk-operation-has-example flags JSON operations without any example', () => {
  const json = (extra) => ({ content: { 'application/json': { schema: {}, ...extra } } });
  const res = checkOperationRules(
    {
      paths: {
        '/a': { get: { responses: { 200: json() } } },
        '/b': { get: { responses: { 200: json({ example: {} }) } } },
        '/c': { post: { requestBody: json({ examples: {} }), responses: { 200: json() } } },
        '/d': { delete: { responses: { 204: {} } } },
      },
    },
    { mode: 'example' }
  );
  assert.deepEqual(res.map((r) => r.path[1]), ['/a']);
});
