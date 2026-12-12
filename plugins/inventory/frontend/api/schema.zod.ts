// Sinh tự động bởi web/scripts/gen-api.mjs từ inventory.openapi.yaml. KHÔNG sửa tay: chạy `npm run gen:api`.
// zod v4, mỗi schema một export (bọc /* @__PURE__ */ để tree-shake). Chỉ form nên import file này.
import { z } from 'zod';

/** Id từ core.openapi.yaml */
const CoreIdSchema = /* @__PURE__ */ (() =>
  z.uuid())();

/** Timestamp từ core.openapi.yaml */
const CoreTimestampSchema = /* @__PURE__ */ (() =>
  z.iso.datetime({ offset: true }))();

export const AttachmentSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: CoreIdSchema,
    resource_id: CoreIdSchema,
    filename: z.string(),
    content_type: z.string(),
    size: z.int(),
    sha256: z.string(),
    created_at: CoreTimestampSchema,
    download_url: z.string(),
    download_expires_at: CoreTimestampSchema,
  }))();

/** UserRef từ core.openapi.yaml */
const CoreUserRefSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: CoreIdSchema,
    name: z.string(),
    email: z.email(),
  }))();

/** Labels từ core.openapi.yaml */
const CoreLabelsSchema = /* @__PURE__ */ (() =>
  z.record(z.string().regex(new RegExp('^[a-z0-9_.-]{1,63}$')), z.string().max(255)))();

export const ResourceSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    version: z.int().min(1).optional(),
    id: CoreIdSchema,
    name: z.string().max(120),
    kind: z.enum(['server', 'database', 'cluster']),
    status: z.enum(['active', 'archived']),
    owner_user_id: CoreIdSchema,
    owner_user: CoreUserRefSchema.optional(),
    scope_id: z.uuid().nullable(),
    labels: CoreLabelsSchema,
    archived_at: CoreTimestampSchema.optional(),
    archive_reason: z.string().optional(),
    created_at: CoreTimestampSchema,
    updated_at: CoreTimestampSchema,
  }))();

/** Resource phía request (bỏ trường readOnly). */
export const ResourceInputSchema = /* @__PURE__ */ (() =>
  ResourceSchema.omit({
    version: true,
    id: true,
    status: true,
    owner_user: true,
    scope_id: true,
    archived_at: true,
    archive_reason: true,
    created_at: true,
    updated_at: true,
  }))();

/** BatchItem từ core.openapi.yaml */
const CoreBatchItemSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: CoreIdSchema,
    version: z.int().min(1),
  }))();

/** BatchItems từ core.openapi.yaml */
const CoreBatchItemsSchema = /* @__PURE__ */ (() =>
  z.array(CoreBatchItemSchema).min(1).max(200))();

/** Body của POST /resources. */
export const CreateResourceBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120),
    kind: z.enum(['server', 'database', 'cluster']),
    owner_user_id: CoreIdSchema.optional(),
    scope_id: CoreIdSchema.optional(),
    labels: CoreLabelsSchema.optional(),
  }))();

/** Body của POST /resources:batchUpdate. */
export const BatchUpdateResourcesBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: CoreBatchItemsSchema,
    labels: z.record(z.string(), z.string().max(255).nullable()).refine((o) => Object.keys(o).length <= 50).optional(),
    status: z.enum(['archived']).optional(),
    reason: z.string().min(1).max(500).optional(),
  }))();

/** Body của POST /resources:batchDelete. */
export const BatchDeleteResourcesBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    items: CoreBatchItemsSchema,
  }))();

/** Body của PATCH /resources/{resource_id}. */
export const UpdateResourceBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120).optional(),
    owner_user_id: CoreIdSchema.optional(),
    labels: z.record(z.string(), z.string().nullable()).optional(),
  }))();

/** Body của POST /resources/{resource_id}:archive. */
export const ArchiveResourceBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    reason: z.string().min(1).max(500),
    dry_run: z.boolean().optional(),
  }))();
