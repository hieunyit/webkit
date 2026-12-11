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
