import { useQuery } from '@tanstack/react-query';
import { useAuth, type components, type WebkitApiClient } from '@hieunyit/webkit-core';
import { versionIfMatch, type JsonObjectSchema } from '@hieunyit/webkit-ui';

// Kiểu sinh từ api/core.openapi.yaml (tag `plugins`, docs/plans/plugin-contract.md v1.3).
type S = components['schemas'];

type I18nText = { [lang: string]: string };
export type PluginCapabilities = S['PluginCapabilities'];
/** Plugin; settings_schema thu hẹp về JSON Schema object mà SchemaForm hiểu. */
export type PluginInfo = Omit<S['Plugin'], 'settings_schema'> & { settings_schema?: JsonObjectSchema | null };
type PluginSettingsResponse = S['PluginSettings'];
export type IntegrationPolicyStatus = S['IntegrationPolicyStatus'];
export type IntegrationPolicy = S['IntegrationPolicy'];

const path = (id: string) => ({ path: { plugin_id: id } });

export const pluginApi = {
  list: (api: WebkitApiClient) => api.GET('/plugins') as Promise<{ items: PluginInfo[] }>,
  get: (api: WebkitApiClient, id: string) => api.GET('/plugins/{plugin_id}', path(id)) as Promise<PluginInfo>,
  setEnabled: (api: WebkitApiClient, p: PluginInfo, on: boolean) =>
    api.POST(on ? '/plugins/{plugin_id}:enable' : '/plugins/{plugin_id}:disable', {
      ...path(p.id),
      ifMatch: versionIfMatch(p.version),
    } as never) as Promise<PluginInfo>,
  approve: (api: WebkitApiClient, p: PluginInfo) =>
    api.POST('/plugins/{plugin_id}:approveCapabilities', {
      ...path(p.id),
      body: { capabilities_hash: p.capabilities_hash },
      ifMatch: versionIfMatch(p.version),
    } as never) as Promise<PluginInfo>,
  settings: (api: WebkitApiClient, id: string) => api.GET('/plugins/{plugin_id}/settings', path(id)),
  patchSettings: (api: WebkitApiClient, id: string, patch: Record<string, unknown>, ifMatch: string | undefined) =>
    api.PATCH('/plugins/{plugin_id}/settings', { ...path(id), body: patch, ifMatch } as never) as Promise<PluginSettingsResponse>,
  // A4: chính sách integration profile (webkit.yaml plugins.integrations) và việc duyệt nó.
  integrations: (api: WebkitApiClient) =>
    api.GET('/integration-policies') as Promise<{ items: IntegrationPolicyStatus[] }>,
  approveIntegration: (api: WebkitApiClient, p: IntegrationPolicyStatus) =>
    api.POST('/integration-policies/{integration_id}:approve', {
      path: { integration_id: p.id },
      body: { policy_hash: p.policy_hash },
    } as never) as Promise<IntegrationPolicyStatus>,
};

export const PLUGINS_KEY = ['admin', 'plugins'] as const;

export function usePlugins() {
  const { api } = useAuth();
  return useQuery({ queryKey: PLUGINS_KEY, queryFn: () => pluginApi.list(api).then((r) => r.items) });
}

export function usePlugin(id: string) {
  const { api } = useAuth();
  return useQuery({ queryKey: [...PLUGINS_KEY, id], queryFn: () => pluginApi.get(api, id) });
}

/** Chuỗi I18n theo ngôn ngữ giao diện. */
export const pick = (v: I18nText | undefined, lang: string) => (v ? (lang.startsWith('en') ? v.en || v.vi : v.vi || v.en) || '' : '');
