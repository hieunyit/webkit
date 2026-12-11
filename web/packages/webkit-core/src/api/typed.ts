// Kiểu an toàn cho path / method / body / response, suy ra từ schema.d.ts (sinh từ api/core.openapi.yaml).
import type { paths } from './schema';
import type { ApiRequestOptions } from './client';

export type HttpMethod = 'get' | 'post' | 'put' | 'patch' | 'delete';

export type PathsFor<M extends HttpMethod> = {
  [P in keyof paths]: paths[P] extends Record<M, infer O> ? ([O] extends [never] ? never : P) : never;
}[keyof paths];

type Op<P extends keyof paths, M extends HttpMethod> = paths[P][M & keyof paths[P]];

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

export type TypedResponse<P extends keyof paths, M extends HttpMethod> = OkData<Op<P, M>>;
export type TypedInitFor<P extends keyof paths, M extends HttpMethod> = TypedInit<Op<P, M>>;

/** Thay {param} trong template bằng giá trị đã encode. */
export function fillPath(template: string, path?: Record<string, unknown>): string {
  return template.replace(/\{([^}]+)\}/g, (_m, key: string) => encodeURIComponent(String(path?.[key] ?? '')));
}
