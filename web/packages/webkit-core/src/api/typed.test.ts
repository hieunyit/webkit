import { expect, expectTypeOf, it, vi } from 'vitest';
import type { components as InventoryComponents, paths as InventoryPaths } from '../../../../../plugins/inventory/frontend/api/schema';
import { createStrictTypedClient, createTypedClient, pluginApi, WebkitApiClient, type components } from '../index';

// Checked by the workspace typecheck without sending the deliberately invalid requests.
function _checkCoreCalls(api: WebkitApiClient, route: '/scope-kinds' | '/scopes:search') {
  const strict = createStrictTypedClient(api);

  // @ts-expect-error the path parameters make init required
  strict.GET('/groups/{group_id}');
  // @ts-expect-error init must include path
  strict.GET('/groups/{group_id}', {});
  // @ts-expect-error the path parameter group_id is required
  strict.GET('/groups/{group_id}', { path: {} });
  // @ts-expect-error the query parameters make init required
  strict.GET('/scopes:search');
  // @ts-expect-error init must include query
  strict.GET('/scopes:search', {});
  // @ts-expect-error the query parameter kind is required
  strict.GET('/scopes:search', { query: {} });
  // @ts-expect-error the request body makes init required
  strict.POST('/groups');
  // @ts-expect-error init must include body
  strict.POST('/groups', {});
  // @ts-expect-error the body field name is required
  strict.POST('/groups', { body: {} });
  // @ts-expect-error the caller must narrow the route before omitting init
  strict.GET(route);

  strict.GET('/scope-kinds');
  strict.GET('/scope-kinds', { query: {} });
  strict.POST('/auth/sessions/current:webauthnChallenge');
  strict.POST('/auth/sessions/current:webauthnChallenge', { body: {} });
  expectTypeOf(strict.GET('/groups/{group_id}', { path: { group_id: 'group' } })).toEqualTypeOf<Promise<components['schemas']['Group']>>();
  expectTypeOf(strict.GET('/scopes:search', { query: { kind: 'inventory.resource' } })).toEqualTypeOf<Promise<{ items: components['schemas']['ScopeRef'][] }>>();
  expectTypeOf(strict.POST('/groups', { body: { name: 'Team' } })).toEqualTypeOf<Promise<components['schemas']['Group']>>();

  api.GET('/scopes:search');
  api.GET('/groups/{group_id}');
  api.POST('/groups');
}

type InventoryCreate = InventoryPaths['/resources']['post'];
type PluginFixture = InventoryPaths & {
  '/preview': {
    post: Omit<InventoryCreate, 'requestBody' | 'parameters'> & {
      parameters: { query: { kind: string } };
      requestBody?: InventoryCreate['requestBody'];
    };
  };
};

function _checkPluginCalls(api: WebkitApiClient) {
  const strict = createStrictTypedClient<PluginFixture>(api);
  // @ts-expect-error the required path and body make init required
  strict.PATCH('/resources/{resource_id}');
  // @ts-expect-error a required body does not supply path
  strict.PATCH('/resources/{resource_id}', { body: {} });
  // @ts-expect-error a required path does not supply body
  strict.PATCH('/resources/{resource_id}', { path: { resource_id: 'resource' } });
  // @ts-expect-error the optional body does not make a required query optional
  strict.POST('/preview', { body: { kind: 'server', name: 'Demo' } });

  strict.GET('/resources');
  strict.GET('/resources', { query: { kind: 'server' } });
  strict.POST('/preview', { query: { kind: 'server' } });
  strict.POST('/preview', { query: { kind: 'server' }, body: { kind: 'server', name: 'Demo' } });
  expectTypeOf(strict.PATCH('/resources/{resource_id}', { path: { resource_id: 'resource' }, body: {} }))
    .toEqualTypeOf<Promise<InventoryComponents['schemas']['Resource']>>();

  createTypedClient<InventoryPaths>(api).POST('/resources');
  createTypedClient<InventoryPaths>(api).GET('/resources/{resource_id}');
}

it('sends strict plugin requests through the shared API transport', async () => {
  const resource = { name: 'Updated' };
  const fetchImpl = vi.fn<typeof fetch>(async () => Response.json(resource));
  const api = new WebkitApiClient({ fetchImpl });
  api.setCsrfToken('csrf');
  api.setCachedEtag('/resources/a%2Fb', '"1"');

  const strict = createStrictTypedClient<InventoryPaths>(pluginApi(api));
  await expect(strict.PATCH('/resources/{resource_id}', { path: { resource_id: 'a/b' }, body: resource })).resolves.toEqual(resource);
  expect(fetchImpl).toHaveBeenCalledWith('/api/v1/resources/a%2Fb', expect.objectContaining({
    method: 'PATCH',
    body: JSON.stringify(resource),
    headers: expect.objectContaining({ 'Content-Type': 'application/merge-patch+json', 'Csrf-Token': 'csrf', 'If-Match': '"1"' }),
  }));
});
