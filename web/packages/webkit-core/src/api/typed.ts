// Kiểu an toàn cho path / method / body / response, suy ra từ schema.d.ts (sinh từ api/core.openapi.yaml).
import type { paths } from './schema';
import type { ApiRequestOptions, WebkitApiClient } from './client';
import type { ListQueryParams } from './types';

export type HttpMethod = 'get' | 'post' | 'put' | 'patch' | 'delete';

/** Mặc định `Paths` = paths của lõi; module truyền `paths` sinh từ spec của mình (gen:api) để dùng createTypedClient. */
export type PathsFor<M extends HttpMethod, Paths = paths> = {
  [P in keyof Paths]: Paths[P] extends Record<M, infer O> ? ([O] extends [never] ? never : P) : never;
}[keyof Paths];

type Op<P extends keyof Paths, M extends HttpMethod, Paths = paths> = Paths[P][M & keyof Paths[P]];

type JsonOf<X> = X extends { content: { 'application/json': infer D } } ? D : undefined;
type Responses<O> = O extends { responses: infer R } ? R : never;
type OkCodes = 200 | 201 | 202;
// Spec dùng allOf [Page, {items: T[]}] nên items sinh ra là `unknown[] & T[]`: thu gọn về T[].
type ItemOf<I> = I extends readonly unknown[] ? I[number] : never;
type FixPage<D> = 'items' extends keyof D
  ? { [K in keyof D]: K extends 'items' ? ItemOf<NonNullable<D[K]>>[] : D[K] }
  : D;
type OkData<O> = [Responses<O>[OkCodes & keyof Responses<O>]] extends [never]
  ? void
  : FixPage<JsonOf<Responses<O>[OkCodes & keyof Responses<O>]>>;

type BodyOf<O> = O extends { requestBody?: infer RB }
  ? NonNullable<RB> extends { content: infer C }
    ? C[keyof C] | FormData
    : never
  : never;

type ParamsOf<O> = O extends { parameters: infer P } ? P : never;
type PathParams<O> = ParamsOf<O> extends { path: infer X } ? X : never;
type QueryParams<O> = ParamsOf<O> extends { query?: infer X } ? NonNullable<X> : never;

export type TypedInit<O> = Omit<ApiRequestOptions, 'method' | 'body' | 'query'> &
  ([PathParams<O>] extends [never] ? { path?: undefined } : { path: PathParams<O> }) &
  ([QueryParams<O>] extends [never] ? { query?: undefined } : { query?: QueryParams<O> }) &
  ([BodyOf<O>] extends [never] ? { body?: undefined } : { body?: BodyOf<O> });

export type TypedResponse<P extends keyof Paths, M extends HttpMethod, Paths = paths> = OkData<Op<P, M, Paths>>;
export type TypedInitFor<P extends keyof Paths, M extends HttpMethod, Paths = paths> = TypedInit<Op<P, M, Paths>>;

/** Thay {param} trong template bằng giá trị đã encode. */
export function fillPath(template: string, path?: Record<string, unknown>): string {
  return template.replace(/\{([^}]+)\}/g, (_m, key: string) => encodeURIComponent(String(path?.[key] ?? '')));
}

/** Client có kiểu cho một bộ `paths` bất kỳ (lõi hoặc module). Dùng chung WebkitApiClient (CSRF, retry 429, hooks). */
export interface TypedClient<Paths> {
  GET<P extends PathsFor<'get', Paths> & keyof Paths>(path: P, init?: TypedInitFor<P, 'get', Paths>): Promise<TypedResponse<P, 'get', Paths>>;
  POST<P extends PathsFor<'post', Paths> & keyof Paths>(path: P, init?: TypedInitFor<P, 'post', Paths>): Promise<TypedResponse<P, 'post', Paths>>;
  PUT<P extends PathsFor<'put', Paths> & keyof Paths>(path: P, init?: TypedInitFor<P, 'put', Paths>): Promise<TypedResponse<P, 'put', Paths>>;
  PATCH<P extends PathsFor<'patch', Paths> & keyof Paths>(path: P, init?: TypedInitFor<P, 'patch', Paths>): Promise<TypedResponse<P, 'patch', Paths>>;
  DELETE<P extends PathsFor<'delete', Paths> & keyof Paths>(path: P, init?: TypedInitFor<P, 'delete', Paths>): Promise<TypedResponse<P, 'delete', Paths>>;
}

type StrictInit<O> = TypedInit<O> &
  (O extends { parameters: { query: infer Q } } ? { query: Q } : unknown) &
  (O extends { requestBody: unknown } ? { body: BodyOf<O> } : unknown);

// Giữ path và init trong cùng tuple để mỗi nhánh của path union phải khớp operation tương ứng.
type StrictArgs<P extends keyof Paths, M extends HttpMethod, Paths> = P extends keyof Paths
  ? Record<never, never> extends StrictInit<Op<P, M, Paths>>
    ? [path: P, init?: StrictInit<Op<P, M, Paths>>]
    : [path: P, init: StrictInit<Op<P, M, Paths>>]
  : never;

/** Client có kiểu buộc truyền path, query và body khi OpenAPI yêu cầu. */
export type StrictTypedClient<Paths = paths> = {
  [M in HttpMethod as Uppercase<M>]: <P extends PathsFor<M, Paths> & keyof Paths>(
    ...args: [path: P, init?: unknown] & StrictArgs<NoInfer<P>, M, Paths>
  ) => Promise<TypedResponse<P, M, Paths>>;
};

/** Dùng schema lõi theo mặc định hoặc truyền `paths` sinh từ OpenAPI của plugin. */
export function createStrictTypedClient<Paths = paths>(client: Pick<WebkitApiClient, 'requestRaw'>): StrictTypedClient<Paths> {
  return createTypedClient<Paths>(client);
}

/**
 * `createTypedClient<ModulePaths>(api)`: GET/POST/... có kiểu cho spec của module
 * (`import type { paths } from './api/schema'`, sinh bởi `npm run gen:api` từ examples/<mod>/api/*.openapi.yaml).
 */
export function createTypedClient<Paths>(client: Pick<WebkitApiClient, 'requestRaw'>): TypedClient<Paths> {
  const call = async (method: string, path: string, init?: unknown) => {
    const { path: pathParams, query, body, ...rest } = (init ?? {}) as ApiRequestOptions & { path?: Record<string, unknown> };
    const res = await client.requestRaw(fillPath(path, pathParams), {
      ...rest,
      method: method as NonNullable<ApiRequestOptions['method']>,
      body,
      query: query as ListQueryParams | undefined,
    });
    return res.data;
  };
  return {
    GET: (p, i) => call('GET', p as string, i),
    POST: (p, i) => call('POST', p as string, i),
    PUT: (p, i) => call('PUT', p as string, i),
    PATCH: (p, i) => call('PATCH', p as string, i),
    DELETE: (p, i) => call('DELETE', p as string, i),
  } as TypedClient<Paths>;
}
