// Sinh tự động bởi web/scripts/gen-api.mjs từ reports.openapi.yaml. KHÔNG sửa tay: chạy `npm run gen:api`.
// zod v4, mỗi schema một export (bọc /* @__PURE__ */ để tree-shake). Chỉ form nên import file này.
import { z } from 'zod';

/** DatasetQuery từ core.openapi.yaml */
const CoreDatasetQuerySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    metrics: z.array(z.string().max(63)).max(20).optional(),
    group_by: z.array(z.string().max(63)).max(5).optional(),
    filters: z.array(z.strictObject({
      field: z.string().max(63),
      op: z.enum(['eq', 'ne', 'in', 'gte', 'lte']).optional(),
      values: z.array(z.string().max(200)).min(1).max(100),
    })).max(20).optional(),
    start_at: z.iso.datetime({ offset: true }).optional(),
    end_at: z.iso.datetime({ offset: true }).optional(),
    limit: z.int().min(0).max(10000).optional(),
    order_by: z.array(z.strictObject({
      field: z.string(),
      is_desc: z.boolean().optional(),
    })).max(5).optional(),
    is_row_level: z.boolean().optional(),
  }))();

export const ReportSourceSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    dataset_id: z.string().max(94),
    query: CoreDatasetQuerySchema,
  }))();

export const ReportDefinitionSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    chart: z.enum(['table', 'bar', 'line']),
    range_days: z.int().min(0).max(366).optional(),
    sources: z.array(ReportSourceSchema).min(1).max(4),
  }))();

export const ReportCreateSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120),
    description: z.string().max(500).optional(),
    is_shared: z.boolean().optional(),
    definition: ReportDefinitionSchema,
  }))();

/** Id từ core.openapi.yaml */
const CoreIdSchema = /* @__PURE__ */ (() =>
  z.uuid())();

/** Timestamp từ core.openapi.yaml */
const CoreTimestampSchema = /* @__PURE__ */ (() =>
  z.iso.datetime({ offset: true }))();

export const ReportSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    id: CoreIdSchema,
    name: z.string(),
    description: z.string(),
    owner_user_id: z.uuid().nullable(),
    is_shared: z.boolean(),
    is_builtin: z.boolean(),
    is_mine: z.boolean(),
    definition: ReportDefinitionSchema,
    version: z.int(),
    created_at: CoreTimestampSchema,
    updated_at: CoreTimestampSchema,
  }))();

/** Report phía request (bỏ trường readOnly). */
export const ReportInputSchema = /* @__PURE__ */ (() =>
  ReportSchema.omit({
    id: true,
    owner_user_id: true,
    is_builtin: true,
    is_mine: true,
    version: true,
    created_at: true,
    updated_at: true,
  }))();

/** I18n từ core.openapi.yaml */
const CoreI18nSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    vi: z.string(),
    en: z.string(),
  }))();

/** DatasetFieldType từ core.openapi.yaml */
const CoreDatasetFieldTypeSchema = /* @__PURE__ */ (() =>
  z.enum(['string', 'integer', 'number', 'boolean', 'date', 'uuid']))();

export const ReportSourceResultSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    dataset_id: z.string(),
    title: CoreI18nSchema.optional(),
    columns: z.array(z.strictObject({
      name: z.string(),
      type: CoreDatasetFieldTypeSchema,
      role: z.enum(['dimension', 'metric']),
    })).optional(),
    rows: z.array(z.array(z.union([z.string(), z.number(), z.boolean()]).nullable())).optional(),
    is_truncated: z.boolean().optional(),
    error: z.strictObject({
      code: z.enum(['permission_denied', 'not_found', 'validation_failed', 'unavailable']),
      required_permission: z.string().optional(),
      detail: z.string().optional(),
    }).optional(),
  }))();

export const ReportRunSchema = /* @__PURE__ */ (() =>
  z.strictObject({
    report_id: CoreIdSchema.optional(),
    chart: z.enum(['table', 'bar', 'line']),
    sources: z.array(ReportSourceResultSchema),
  }))();

/** Body của POST /reports:preview. */
export const PreviewReportBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    definition: ReportDefinitionSchema,
  }))();

/** Body của PATCH /reports/{report_id}. */
export const UpdateReportBodySchema = /* @__PURE__ */ (() =>
  z.strictObject({
    name: z.string().min(1).max(120).optional(),
    description: z.string().max(500).optional(),
    is_shared: z.boolean().optional(),
    definition: ReportDefinitionSchema.optional(),
  }))();
