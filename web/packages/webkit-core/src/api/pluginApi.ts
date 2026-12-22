import type { WebkitApiClient } from './client';

const REQUESTS = [
  'get', 'post', 'patch', 'put', 'delete', 'GET', 'POST', 'PUT', 'PATCH', 'DELETE',
  'getBaseUrl', 'requestRaw', 'exportCsv', 'downloadBlob', 'upload', 'pollOperation', 'reportClientError', 'getCachedEtag',
] as const satisfies readonly (keyof WebkitApiClient)[];
const CORE_ONLY = ['setHooks', 'setCsrfToken', 'getCsrfToken', 'setCachedEtag', 'clearEtagCache'] as const satisfies readonly (keyof WebkitApiClient)[];

const facades = new WeakMap<WebkitApiClient, WebkitApiClient>();

/**
 * Bản `api` đưa cho plugin: mọi hàm gửi request như thường, nhưng các hàm đổi trạng thái của client dùng chung (hook 401 và
 * xác thực lại, CSRF, cache ETag) ném lỗi. Cùng một client luôn cho cùng một đối tượng, nên dùng được trong deps của hook.
 */
export function pluginApi(client: WebkitApiClient): WebkitApiClient {
  let facade = facades.get(client);
  if (!facade) {
    const methods: Record<string, unknown> = {};
    for (const name of REQUESTS) methods[name] = (client[name] as (...args: unknown[]) => unknown).bind(client);
    for (const name of CORE_ONLY) {
      methods[name] = () => {
        throw new Error(`api.${name}() belongs to the core and is not available in plugins`);
      };
    }
    facade = Object.freeze(methods) as unknown as WebkitApiClient;
    facades.set(client, facade);
  }
  return facade;
}
