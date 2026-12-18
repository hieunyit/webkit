// Sinh tự động bởi web/scripts/gen-api.mjs từ dxfix.openapi.yaml. KHÔNG sửa tay: chạy `npm run gen:api`.
// zod v4, mỗi schema một export (bọc /* @__PURE__ */ để tree-shake). Chỉ form nên import file này.
import { z } from 'zod';

/** Id từ core.openapi.yaml */
const CoreIdSchema = /* @__PURE__ */ (() =>
  z.uuid())();

export const DxfixAttributesSchema = /* @__PURE__ */ (() =>
  z.strictObject({}))();

/** Timestamp từ core.openapi.yaml */
const CoreTimestampSchema = /* @__PURE__ */ (() =>
  z.iso.datetime({ offset: true }))();

export const DxfixItemSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: CoreIdSchema,
    name: z.string().max(120),
    status: z.enum(['active', 'archived']),
    attributes: DxfixAttributesSchema,
    version: z.int(),
    created_at: CoreTimestampSchema,
    updated_at: CoreTimestampSchema,
    owner_id: z.uuid().nullable(),
    owner_name: z.string().nullable(),
  }))();

/** DxfixItem phía request (bỏ trường readOnly). */
export const DxfixItemInputSchema = /* @__PURE__ */ (() =>
  DxfixItemSchema.omit({
    id: true,
    version: true,
    created_at: true,
    updated_at: true,
    owner_id: true,
    owner_name: true,
  }))();

export const DxfixCreateSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120),
    status: z.enum(['active', 'archived']).optional(),
    attributes: DxfixAttributesSchema,
  }))();

export const DxfixAttributesPatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({}))();

export const DxfixPatchSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120).optional(),
    status: z.enum(['active', 'archived']).optional(),
    attributes: DxfixAttributesPatchSchema.optional(),
  }))();
