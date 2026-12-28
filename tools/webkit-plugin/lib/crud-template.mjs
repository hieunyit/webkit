/**
 * The CRUD sample of `webkit-plugin new <id> --crud [--fields <json>]`. Kept separate from the minimal scaffold so the
 * default path stays small.
 *
 * What it generates must pass the gates of the repo as is (tools/webkit-plugin/test/generated-e2e.sh runs them in CI):
 * gofmt + golangci-lint, the Spectral rules of api/.spectral.yaml, the migration guard of the server, the plugin's own
 * Go tests on a real database (responses checked against its OpenAPI document), and the web typecheck/lint/tests.
 * Go sources are written with 4-space indents and converted to tabs by goSrc (gofmt indents with tabs).
 */

/** Converts the 4-space indentation of a Go template to tabs. Alignment inside a line stays spaces, as in gofmt. */
const goSrc = (s) => s.replace(/^((?: {4})+)/gm, (m) => '\t'.repeat(m.length / 4));

const GO_TYPE = { string: 'string', enum: 'string', integer: 'int64', number: 'float64', boolean: 'bool' };

/** A valid and an invalid sample value of a field, as Go expressions (for the generated test). */
function samples(field) {
  switch (field.type) {
    case 'string':
      return ['"Sample text"', '42'];
    case 'enum':
      return [JSON.stringify(field.values[0]), '"not_a_value"'];
    case 'integer':
      return ['3', '2.5'];
    case 'number':
      return ['1.5', '"abc"'];
    default:
      return ['true', '"yes"'];
  }
}

/** The JSON Schema of a field in the OpenAPI document (nullable: the PATCH body, where null removes the value). */
function fieldSchema(field, nullable) {
  // A yes/no field is never nullable (Spectral wk-boolean-prefix): the form always sends true or false.
  const null_ = nullable && !field.required && field.type !== 'boolean';
  const type = field.type === 'enum' ? 'string' : field.type;
  const parts = [`type: ${null_ ? `[${type}, 'null']` : type}`];
  if (field.type === 'string') parts.push(...(field.required ? ['minLength: 1'] : []), 'maxLength: 4000');
  if (field.type === 'enum') parts.push(`enum: [${field.values.join(', ')}${null_ ? ', null' : ''}]`);
  return `{ ${parts.join(', ')} }`;
}

/** Go source of the check of one field (case body of validateAttribute). */
function goCheck(field) {
  const v = `var v ${GO_TYPE[field.type]}`;
  const bad = 'return true, false';
  let cond = 'json.Unmarshal(raw, &v) != nil';
  if (field.type === 'string') cond += `${field.required ? ' || strings.TrimSpace(v) == ""' : ''} || utf8.RuneCountInString(v) > 4000`;
  if (field.type === 'enum') cond += ` || !slices.Contains([]string{${field.values.map((x) => JSON.stringify(x)).join(', ')}}, v)`;
  return `    case ${JSON.stringify(field.name)}:
        ${v}
        if ${cond} {
            ${bad}
        }`;
}

export function crudProfile({ id, resource, P, display, gomod, migrationName, fields = [], directory = false }) {
  // directory (new --profile): every record keeps its owner (the user who created it) and the API shows the owner's
  // name, read through the Directory SDK (capabilities.use: [iam.directory], module.UserNames: one batched read).
  const ownerProps = directory
    ? `
        owner_id:
          type: [string, 'null']
          format: uuid
          description: Người tạo (user id); null khi tạo bởi service account
          readOnly: true
        owner_name:
          type: [string, 'null']
          description: Tên người tạo, đọc qua Directory SDK (iam.directory); null khi không đọc được
          readOnly: true`
    : '';
  const collection = `/${resource}`;
  const today = new Date().toISOString().slice(0, 10);
  const core = '../../../api/core.openapi.yaml#/components';
  const filterable = fields.filter((f) => f.type === 'enum' || f.type === 'boolean');
  const required = fields.filter((f) => f.required).map((f) => f.name);
  const valueLabels = (lang) =>
    Object.fromEntries(filterable.filter((f) => f.type === 'enum').map((f) => [f.name, Object.fromEntries(f.values.map((v) => [v, f.valueLabels?.[v]?.[lang] ?? v.charAt(0).toUpperCase() + v.slice(1).replace(/[_-]/g, ' ')]))]));

  // ---------------------------------------------------------------- OpenAPI
  const attrProps = (nullable) =>
    fields.length ? `\n      properties:\n${fields.map((f) => `        ${f.name}: ${fieldSchema(f, nullable)}`).join('\n')}` : '\n      properties: {}';
  const attrsSchema = (name, nullable, withRequired) => `    ${name}:
      type: object
      additionalProperties: false${attrProps(nullable)}${withRequired && required.length ? `\n      required: [${required.join(', ')}]` : ''}`;
  const attrQuery = filterable
    .map(
      (f) => `        - name: attrs.${f.name}
          in: query
          schema:
            ${f.type === 'enum' ? `type: string\n            enum: [${f.values.join(', ')}]` : 'type: boolean'}`,
    )
    .join('\n');
  const spec = `openapi: 3.1.0
info:
  title: ${display} plugin API
  version: 1.0.0
  x-changelog: # newest first; add an entry with every API change (Spectral wk-changelog)
    - version: 1.0.0
      date: '${today}'
      changes:
        - 'CRUD sample generated by webkit-plugin new --crud.'
x-module: ${id}
x-permissions: [${id}:read, ${id}:write]
servers:
  - url: /api/v1
tags:
  - name: ${id}
paths:
  ${collection}:
    get:
      operationId: list${P}
      summary: Danh sách ${display}
      x-summary-en: List ${display}
      tags: [${id}]
      x-permission: ${id}:read
      parameters:
        - $ref: '${core}/parameters/PageSize'
        - $ref: '${core}/parameters/PageToken'
        - $ref: '${core}/parameters/IncludeTotal'
        - $ref: '${core}/parameters/OrderBy'
        - name: q
          in: query
          description: Tìm theo tên (ít nhất 2 ký tự)
          schema:
            type: string
            minLength: 2
        - name: status
          in: query
          schema:
            type: string
            enum: [active, archived]
        - name: created_at_after
          in: query
          schema:
            $ref: '${core}/schemas/Timestamp'
        - name: created_at_before
          in: query
          schema:
            $ref: '${core}/schemas/Timestamp'${attrQuery ? `\n${attrQuery}` : ''}
      responses:
        '200':
          description: Một trang ${display}
          content:
            application/json:
              schema:
                allOf:
                  - $ref: '${core}/schemas/Page'
                  - type: object
                    properties:
                      items:
                        type: array
                        items:
                          $ref: '#/components/schemas/${P}Item'
        '400':
          $ref: '${core}/responses/BadRequest'
        '401':
          $ref: '${core}/responses/Unauthorized'
        '403':
          $ref: '${core}/responses/Forbidden'
    post:
      operationId: create${P}
      summary: Tạo ${display}
      x-summary-en: Create ${display}
      tags: [${id}]
      x-permission: ${id}:write
      parameters:
        - $ref: '${core}/parameters/IdempotencyKey'
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/${P}Create'
      responses:
        '201':
          description: Bản ghi đã tạo
          headers:
            Location:
              $ref: '${core}/headers/Location'
            ETag:
              $ref: '${core}/headers/ETag'
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/${P}Item'
        '400':
          $ref: '${core}/responses/BadRequest'
        '401':
          $ref: '${core}/responses/Unauthorized'
        '403':
          $ref: '${core}/responses/Forbidden'
        '409':
          $ref: '${core}/responses/Conflict'
        '422':
          $ref: '${core}/responses/ValidationFailed'
  ${collection}/{item_id}:
    parameters:
      - name: item_id
        in: path
        required: true
        schema:
          $ref: '${core}/schemas/Id'
    get:
      operationId: get${P}
      summary: Chi tiết ${display}
      x-summary-en: Get ${display}
      tags: [${id}]
      x-permission: ${id}:read
      parameters:
        - $ref: '${core}/parameters/IfNoneMatch'
      responses:
        '200':
          description: Bản ghi
          headers:
            ETag:
              $ref: '${core}/headers/ETag'
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/${P}Item'
        '304':
          description: Không thay đổi
        '401':
          $ref: '${core}/responses/Unauthorized'
        '403':
          $ref: '${core}/responses/Forbidden'
        '404':
          $ref: '${core}/responses/NotFound'
    patch:
      operationId: update${P}
      summary: Sửa ${display} (JSON Merge Patch)
      x-summary-en: Update ${display} (JSON Merge Patch)
      tags: [${id}]
      x-permission: ${id}:write
      parameters:
        - $ref: '${core}/parameters/IfMatch'
      requestBody:
        required: true
        content:
          application/merge-patch+json:
            schema:
              $ref: '#/components/schemas/${P}Patch'
      responses:
        '200':
          description: Bản ghi sau khi sửa
          headers:
            ETag:
              $ref: '${core}/headers/ETag'
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/${P}Item'
        '400':
          $ref: '${core}/responses/BadRequest'
        '401':
          $ref: '${core}/responses/Unauthorized'
        '403':
          $ref: '${core}/responses/Forbidden'
        '404':
          $ref: '${core}/responses/NotFound'
        '412':
          $ref: '${core}/responses/PreconditionFailed'
        '422':
          $ref: '${core}/responses/ValidationFailed'
        '428':
          $ref: '${core}/responses/PreconditionRequired'
    delete:
      operationId: delete${P}
      summary: Xoá ${display}
      x-summary-en: Delete ${display}
      tags: [${id}]
      x-permission: ${id}:write
      parameters:
        - $ref: '${core}/parameters/IfMatch'
      responses:
        '204':
          description: Đã xoá
        '401':
          $ref: '${core}/responses/Unauthorized'
        '403':
          $ref: '${core}/responses/Forbidden'
        '404':
          $ref: '${core}/responses/NotFound'
        '412':
          $ref: '${core}/responses/PreconditionFailed'
        '428':
          $ref: '${core}/responses/PreconditionRequired'
components:
  schemas:
    ${P}Item:
      type: object
      required: [id, name, status, attributes, version, created_at, updated_at${directory ? ', owner_id, owner_name' : ''}]
      additionalProperties: false
      properties:
        id:
          $ref: '${core}/schemas/Id'
          readOnly: true
        name:
          type: string
          maxLength: 120
        status:
          type: string
          enum: [active, archived]
        attributes:
          $ref: '#/components/schemas/${P}Attributes'
        version:
          type: integer
          description: Phiên bản (ETag); gửi lại trong If-Match khi sửa hoặc xoá
          readOnly: true
        created_at:
          $ref: '${core}/schemas/Timestamp'
          readOnly: true
        updated_at:
          $ref: '${core}/schemas/Timestamp'
          readOnly: true${ownerProps}
${attrsSchema(`${P}Attributes`, false, true)}
    ${P}Create:
      type: object
      required: [name, attributes]
      additionalProperties: false
      properties:
        name:
          type: string
          minLength: 1
          maxLength: 120
        status:
          type: string
          enum: [active, archived]
        attributes:
          $ref: '#/components/schemas/${P}Attributes'
    ${P}Patch:
      type: object
      additionalProperties: false
      properties:
        name:
          type: string
          minLength: 1
          maxLength: 120
        status:
          type: string
          enum: [active, archived]
        attributes:
          $ref: '#/components/schemas/${P}AttributesPatch'
${attrsSchema(`${P}AttributesPatch`, true, false)}
`;

  // ---------------------------------------------------------------- Go
  const fieldImports = new Set(['encoding/json', 'sort']);
  if (fields.some((f) => f.type === 'string')) fieldImports.add('unicode/utf8');
  if (fields.some((f) => f.type === 'string' && f.required)) fieldImports.add('strings');
  if (fields.some((f) => f.type === 'enum')) fieldImports.add('slices');
  const fieldsGo = goSrc(`package backend

// Custom fields of ${display} (generated from --fields), stored in the jsonb column attributes. The OpenAPI schemas
// ${P}Attributes and ${P}AttributesPatch say the same: change both together.

import (
${[...fieldImports].sort().map((p) => `    "${p}"`).join('\n')}

    apierr "github.com/hieunyit/webkit/go/platform/errors"
)

// requiredAttributes must be present on every record.
var requiredAttributes = []string{${required.map((n) => JSON.stringify(n)).join(', ')}}

${filterable.length ? `// filterableAttributes may be filtered with ?attrs.<name>=<value> on the list.
var filterableAttributes = map[string]bool{${filterable.map((f) => `${JSON.stringify(f.name)}: true`).join(', ')}}

` : ''}// validateAttribute checks one value. known is false for a name that is not a field.
${fields.length ? `func validateAttribute(name string, raw json.RawMessage) (known, valid bool) {
    switch name {
${fields.map(goCheck).join('\n')}
    default:
        return false, false
    }
    return true, true
}` : `func validateAttribute(string, json.RawMessage) (known, valid bool) {
    return false, false // no custom field yet (webkit-plugin new --crud --fields)
}`}

// attributeErrors returns the problems of a complete attributes object (sorted, for a stable 422).
func attributeErrors(attrs map[string]json.RawMessage) []apierr.FieldError {
    var errs []apierr.FieldError
    for name, raw := range attrs {
        known, valid := validateAttribute(name, raw)
        if !known {
            errs = append(errs, apierr.Field("/attributes/"+name, "invalid_format", "Unknown field"))
        } else if !valid {
            errs = append(errs, apierr.Field("/attributes/"+name, "invalid_format", "Invalid value"))
        }
    }
    for _, name := range requiredAttributes {
        if _, ok := attrs[name]; !ok {
            errs = append(errs, apierr.Field("/attributes/"+name, "required", "This field is required"))
        }
    }
    sort.Slice(errs, func(i, j int) bool { return errs[i].Pointer < errs[j].Pointer })
    return errs
}
`);

  const filterGo = filterable.length
    ? `

    // ?attrs.<name>=<value> on the choice and yes/no fields (fields.go).
    AttrsColumn:     "t.attributes",
    AttrsFilterable: filterableAttributes,`
    : '';
  const handlersGo = goSrc(`package backend

import (
    "bytes"
    "context"
    "encoding/json"
    "fmt"
    "net/http"
    "strings"
    "time"

    "github.com/go-chi/chi/v5"
    "github.com/google/uuid"
    "github.com/jackc/pgx/v5"

    "github.com/hieunyit/webkit/go/module"
    "github.com/hieunyit/webkit/go/platform/db"
    apierr "github.com/hieunyit/webkit/go/platform/errors"
    "github.com/hieunyit/webkit/go/platform/etag"
    "github.com/hieunyit/webkit/go/platform/httpx"
    "github.com/hieunyit/webkit/go/platform/pagination"
    "github.com/hieunyit/webkit/go/platform/query"
    "github.com/hieunyit/webkit/go/platform/validate"
)

// Item is one ${display} record (schema ${P}Item of api/${id}.openapi.yaml). The db tags name the columns: the list
// reads its sort keys from them (pagination.ListSource.Key).
type Item struct {
    ID         uuid.UUID                  \`json:"id" db:"id"\`
    Name       string                     \`json:"name" db:"name"\`
    Status     string                     \`json:"status" db:"status"\`
    Attributes map[string]json.RawMessage \`json:"attributes" db:"attributes"\`
    Version    int64                      \`json:"version" db:"version"\`
    CreatedAt  time.Time                  \`json:"created_at" db:"created_at"\`
    UpdatedAt  time.Time                  \`json:"updated_at" db:"updated_at"\`${directory ? `
    OwnerID    *uuid.UUID                 \`json:"owner_id" db:"owner_id"\`
    OwnerName  *string                    \`json:"owner_name" db:"-"\` // withOwnerNames (directory.go)` : ''}
}

const (
    selectItem = \`SELECT t.id, t.name, t.status, t.attributes, t.version, t.created_at, t.updated_at${directory ? ', t.owner_id' : ''} FROM ${id}.${id} t\`
    returning  = \`RETURNING id, name, status, attributes, version, created_at, updated_at${directory ? ', owner_id' : ''}\`
)

// listSchema is the allowlist of filters and sort keys of GET ${collection} (platform/query): status, created_at
// ranges, q on the name${filterable.length ? ', and attrs.<field> for the choice and yes/no fields' : ''}.
var listSchema = query.Schema{
    Fields: map[string]query.FieldSpec{
        "status":     {Column: "t.status", Kind: query.KindString, Enum: []string{"active", "archived"}},
        "created_at": {Column: "t.created_at", Kind: query.KindTime, TimeCol: true},
        "updated_at": {Column: "t.updated_at", Kind: query.KindTime, TimeCol: true},
    },
    SearchColumns: []string{"t.name"},
    SortFields:    map[string]string{"name": "t.name", "created_at": "t.created_at", "updated_at": "t.updated_at", "id": "t.id"},
    DefaultSort:   []query.SortTerm{{Field: "created_at", Column: "t.created_at", Desc: true}},
    IDColumn:      "t.id",${filterGo}
}

type querier interface {
    Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// one runs a statement that returns exactly one record; no row is 404.
func one(ctx context.Context, q querier, sql string, args ...any) (Item, error) {
    rows, _ := q.Query(ctx, sql, args...) // the error is reported by CollectExactlyOneRow
    it, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[Item])
    return it, db.NotFound(err)
}

func itemID(r *http.Request) (uuid.UUID, error) {
    id, err := uuid.Parse(chi.URLParam(r, "item_id"))
    if err != nil {
        return uuid.Nil, apierr.NotFound()
    }
    return id, nil
}

// handleList: GET ${collection} (page_size, page_token, include_total, order_by, q, filters).
func (m *Module) handleList(w http.ResponseWriter, r *http.Request) {
    pagination.ServeList(w, r, m.deps.Pages, listSchema, pagination.ListSource[Item]{
        Fetch: func(ctx context.Context, where string, args []any, orderBy string, limit int) ([]Item, error) {
            // where and orderBy are built by platform/query from the allowlist above, never from raw input.
            rows, _ := m.deps.DB.Query(ctx, fmt.Sprintf("%s WHERE %s ORDER BY %s LIMIT %d", selectItem, where, orderBy, limit), args...)
${directory ? `            items, err := pgx.CollectRows(rows, pgx.RowToStructByName[Item])
            if err != nil {
                return nil, err
            }
            return items, withOwnerNames(ctx, m.deps.Directory, items) // one batched read for the page, never per row
` : `            return pgx.CollectRows(rows, pgx.RowToStructByName[Item])
`}        },
        Count: func(ctx context.Context, where string, args []any) (n int64, err error) {
            err = m.deps.DB.QueryRow(ctx, "SELECT count(*) FROM ${id}.${id} t WHERE "+where, args...).Scan(&n)
            return n, err
        },
    })
}

// handleGet: GET ${collection}/{item_id}, with ETag and If-None-Match.
func (m *Module) handleGet(w http.ResponseWriter, r *http.Request) {
    id, err := itemID(r)
    if err != nil {
        httpx.Fail(w, r, err)
        return
    }
    it, err := one(r.Context(), m.deps.DB, selectItem+" WHERE t.id = $1", id)
    if err != nil {
        httpx.Fail(w, r, err)
        return
    }
    if etag.CheckIfNoneMatch(w, r, it.Version) {
        return
    }
${directory ? `    if it, err = m.withOwnerName(r.Context(), it); err != nil {
        httpx.Fail(w, r, err)
        return
    }
` : ''}    httpx.JSON(w, http.StatusOK, it)
}

type createBody struct {
    Name       string                     \`json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"Name must be 1-120 characters"\`
    Status     string                     \`json:"status" validate:"oneof=active|archived" msg:"Status must be active or archived"\`
    Attributes map[string]json.RawMessage \`json:"attributes"\`
}

// handleCreate: POST ${collection} (201 with Location and ETag; Idempotency-Key is handled by the core middleware).
func (m *Module) handleCreate(w http.ResponseWriter, r *http.Request) {
    var body createBody
    if err := httpx.Decode(r, &body); err != nil {
        httpx.Fail(w, r, err)
        return
    }
    if body.Status == "" {
        body.Status = "active"
    }
    if body.Attributes == nil {
        body.Attributes = map[string]json.RawMessage{}
    }
    errs := append(validate.Fields(&body), attributeErrors(body.Attributes)...)
    if len(errs) > 0 {
        httpx.Fail(w, r, apierr.Validation(errs...))
        return
    }
    it, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Item, *module.Change, error) {
${directory ? `        it, err := one(r.Context(), tx, \`INSERT INTO ${id}.${id} (id, name, status, attributes, owner_id) VALUES ($1, $2, $3, $4, $5) \`+returning,
            db.NewID(), strings.TrimSpace(body.Name), body.Status, body.Attributes, ownerOf(r.Context()))` : `        it, err := one(r.Context(), tx, \`INSERT INTO ${id}.${id} (id, name, status, attributes) VALUES ($1, $2, $3, $4) \`+returning,
            db.NewID(), strings.TrimSpace(body.Name), body.Status, body.Attributes)`}
        return it, &module.Change{Audit: module.AuditEntry{Action: "${id}.create", TargetType: "${id}", TargetID: it.ID,
            Changes: map[string]any{"name": it.Name, "status": it.Status, "attributes": it.Attributes}}}, err
    })
    if err != nil {
        httpx.Fail(w, r, err)
        return
    }
${directory ? `    if it, err = m.withOwnerName(r.Context(), it); err != nil {
        httpx.Fail(w, r, err)
        return
    }
` : ''}    etag.Set(w, it.Version)
    w.Header().Set("Location", "/api/v1${collection}/"+it.ID.String())
    httpx.JSON(w, http.StatusCreated, it)
}

type patchBody struct {
    Name       *string                    \`json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"Name must be 1-120 characters"\`
    Status     *string                    \`json:"status" validate:"oneof=active|archived" msg:"Status must be active or archived"\`
    Attributes map[string]json.RawMessage \`json:"attributes"\` // null removes an optional field
}

// handlePatch: PATCH ${collection}/{item_id} (JSON Merge Patch; If-Match required, 428 and 415 come from the router).
func (m *Module) handlePatch(w http.ResponseWriter, r *http.Request) {
    id, err := itemID(r)
    if err != nil {
        httpx.Fail(w, r, err)
        return
    }
    var patch patchBody
    if err := validate.DecodeMergePatch(r, &patch); err != nil {
        httpx.Fail(w, r, err)
        return
    }
    it, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Item, *module.Change, error) {
        old, err := one(r.Context(), tx, selectItem+" WHERE t.id = $1 FOR UPDATE", id)
        if err != nil {
            return Item{}, nil, err
        }
        if err := etag.CheckIfMatch(r, old.Version); err != nil {
            return Item{}, nil, err
        }
        next, diff := old, map[string]any{}
        if patch.Name != nil && strings.TrimSpace(*patch.Name) != old.Name {
            next.Name = strings.TrimSpace(*patch.Name)
            diff["name"] = next.Name
        }
        if patch.Status != nil && *patch.Status != old.Status {
            next.Status = *patch.Status
            diff["status"] = next.Status
        }
        if patch.Attributes != nil {
            next.Attributes = map[string]json.RawMessage{}
            for k, v := range old.Attributes {
                next.Attributes[k] = v
            }
            for k, v := range patch.Attributes {
                if string(v) == "null" {
                    delete(next.Attributes, k)
                } else {
                    next.Attributes[k] = v
                }
            }
            if errs := attributeErrors(next.Attributes); len(errs) > 0 {
                return Item{}, nil, apierr.Validation(errs...)
            }
            if !sameJSON(old.Attributes, next.Attributes) {
                diff["attributes"] = next.Attributes
            }
        }
        if len(diff) == 0 {
            return old, nil, nil
        }
        next, err = one(r.Context(), tx, \`UPDATE ${id}.${id} SET name = $2, status = $3, attributes = $4, version = version + 1, updated_at = now()
            WHERE id = $1 \`+returning, id, next.Name, next.Status, next.Attributes)
        return next, &module.Change{Audit: module.AuditEntry{Action: "${id}.update", TargetType: "${id}", TargetID: id, Changes: diff}}, err
    })
    if err != nil {
        httpx.Fail(w, r, err)
        return
    }
${directory ? `    if it, err = m.withOwnerName(r.Context(), it); err != nil {
        httpx.Fail(w, r, err)
        return
    }
` : ''}    etag.Set(w, it.Version)
    httpx.JSON(w, http.StatusOK, it)
}

// handleDelete: DELETE ${collection}/{item_id} (If-Match required).
func (m *Module) handleDelete(w http.ResponseWriter, r *http.Request) {
    id, err := itemID(r)
    if err != nil {
        httpx.Fail(w, r, err)
        return
    }
    _, err = module.Write(r.Context(), m.deps, func(tx pgx.Tx) (struct{}, *module.Change, error) {
        old, err := one(r.Context(), tx, selectItem+" WHERE t.id = $1 FOR UPDATE", id)
        if err != nil {
            return struct{}{}, nil, err
        }
        if err := etag.CheckIfMatch(r, old.Version); err != nil {
            return struct{}{}, nil, err
        }
        _, err = tx.Exec(r.Context(), \`DELETE FROM ${id}.${id} WHERE id = $1\`, id)
        return struct{}{}, &module.Change{Audit: module.AuditEntry{Action: "${id}.delete", TargetType: "${id}", TargetID: id,
            Changes: map[string]any{"name": old.Name}}}, err
    })
    if err != nil {
        httpx.Fail(w, r, err)
        return
    }
    w.WriteHeader(http.StatusNoContent)
}

// sameJSON compares two attribute objects by value (key order and spacing do not matter).
func sameJSON(a, b map[string]json.RawMessage) bool {
    canon := func(m map[string]json.RawMessage) []byte {
        v := map[string]any{}
        for k, raw := range m {
            var x any
            _ = json.Unmarshal(raw, &x) // values were validated
            v[k] = x
        }
        out, _ := json.Marshal(v) // map keys are sorted
        return out
    }
    return bytes.Equal(canon(a), canon(b))
}
`);

  const pluginGo = goSrc(`// Package backend is the Go side of the ${id} plugin (module.Plugin): a CRUD sample of ${display}.
//
// Rules (enforced by \`webkit-plugin check\`): only public webkit packages; no os.Getenv (use Deps.Secrets), no
// net.Dial / http.DefaultClient (use Deps.HTTP), no database/sql or own pgx pools (use Deps.DB), no exec/syscall/
// unsafe, no file writes outside the temp dir (Deps.Workspace has the quota, TTL and cleanup), goroutines via
// Deps.Go.
package backend

import (
    "context"
    "embed"
    "io/fs"

    "github.com/hieunyit/webkit/go/module"

    "${gomod}/plugins/${id}"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Module is the ${id} plugin.
type Module struct {
    module.Base
    deps module.Deps
}

// New is the constructor named in plugin.yaml (backend.constructor).
func New() module.Plugin { return &Module{} }

// Name is the plugin id (== plugin.yaml id).
func (*Module) Name() string { return "${id}" }

// Manifest returns plugin.yaml (embedded by the plugin root package).
func (*Module) Manifest() []byte { return ${id}.Manifest }

// Permissions must be covered by capabilities.permissions.
func (*Module) Permissions() []module.Permission {
    return []module.Permission{
        module.Perm("${id}:read", "Xem ${display}", "Read ${display}", module.RoleOwner, module.RoleEditor, module.RoleViewer),
        module.Perm("${id}:write", "Quản lý ${display}", "Manage ${display}", module.RoleOwner, module.RoleEditor),
    }
}

// AuditActions must be covered by capabilities.audit_actions.
func (*Module) AuditActions() []module.AuditAction {
    return []module.AuditAction{
        module.Action("${id}.create", "Tạo ${display}", "Create ${display}").WithFields("name", "status", "attributes"),
        module.Action("${id}.update", "Sửa ${display}", "Update ${display}").WithFields("name", "status", "attributes"),
        module.Action("${id}.delete", "Xoá ${display}", "Delete ${display}").WithFields("name"),
    }
}

// Migrations touch only schema ${id}.
func (*Module) Migrations() fs.FS {
    sub, _ := fs.Sub(migrationFS, "migrations") // cannot fail: the directory is embedded
    return sub
}

// Init keeps the plugin-scoped Deps (own DB pool, egress-limited HTTP client, declared secrets).
func (m *Module) Init(_ context.Context, d module.Deps) error {
    m.deps = d
    return nil
}

// Routes must stay under capabilities.routes.
func (m *Module) Routes(r module.Router) {
    r.GET("${collection}", m.handleList, module.Require("${id}:read"), module.Summary("List ${display}"))
    r.POST("${collection}", m.handleCreate, module.Require("${id}:write"), module.Summary("Create ${display}"))
    r.GET("${collection}/{item_id}", m.handleGet, module.Require("${id}:read"), module.Summary("Get ${display}"))
    r.PATCH("${collection}/{item_id}", m.handlePatch, module.Require("${id}:write"), module.MergePatch(), module.RequireIfMatch(),
        module.Summary("Update ${display}"))
    r.DELETE("${collection}/{item_id}", m.handleDelete, module.Require("${id}:write"), module.RequireIfMatch(),
        module.Summary("Delete ${display}"))
}
`);

  const validAttrs = fields.filter((f) => f.required).map((f) => `"${f.name}": ${samples(f)[0]}`);
  const optional = fields.find((f) => !f.required);
  const firstField = fields[0];
  const crudTest = goSrc(`package backend_test

import (
    "net/http"
    "testing"

    "github.com/hieunyit/webkit/go/testkit"

    "${gomod}/plugins/${id}/backend"
)

// newEnv runs the plugin on WEBKIT_TEST_DB (skipped when unset): core audit, the plugin schema freshly migrated, and
// every response checked against api/${id}.openapi.yaml.
func newEnv(t *testing.T, perms ...string) *testkit.Env {
    return testkit.NewWithDBContract(t, testkit.Allow(perms...), "../api/${id}.openapi.yaml", backend.New())
}

func etagOf(t *testing.T, r testkit.Resp) string {
    t.Helper()
    tag := r.Header().Get("ETag")
    if tag == "" {
        t.Fatalf("no ETag: %d %s", r.Code, r.Body)
    }
    return tag
}

func TestCRUD(t *testing.T) {
    e := newEnv(t, "${id}:read", "${id}:write")
    attrs := map[string]any{${validAttrs.join(', ')}}

    created := e.Do("POST", "/api/v1${collection}", map[string]any{"name": "  First  ", "attributes": attrs})
    if created.Code != http.StatusCreated || created.Header().Get("Location") == "" || created.JSON()["name"] != "First" {
        t.Fatalf("create: %d %s", created.Code, created.Body)
    }
    id, _ := created.JSON()["id"].(string)${directory ? `
    if created.JSON()["owner_id"] != e.Actor.String() {
        t.Fatalf("owner_id %v, want the actor %s", created.JSON()["owner_id"], e.Actor)
    }` : ''}
    path := "/api/v1${collection}/" + id
    tag := etagOf(t, created)

    if r := e.Do("GET", path, nil); r.Code != http.StatusOK || etagOf(t, r) != tag {
        t.Fatalf("get: %d %s", r.Code, r.Body)
    }
    if r := e.Do("GET", path, nil, testkit.Header("If-None-Match", tag)); r.Code != http.StatusNotModified {
        t.Fatalf("If-None-Match: %d", r.Code)
    }
    list := e.Do("GET", "/api/v1${collection}?q=fir&status=active&include_total=true&order_by=name", nil)
    if list.Code != http.StatusOK || list.JSON()["total_size"] != float64(1) {
        t.Fatalf("list: %d %s", list.Code, list.Body)
    }
    if r := e.Do("GET", "/api/v1${collection}?status=archived&include_total=true", nil); r.JSON()["total_size"] != float64(0) {
        t.Fatalf("status filter: %s", r.Body)
    }

    patch := testkit.ContentType("application/merge-patch+json")
    if r := e.Do("PATCH", path, map[string]any{"name": "Second"}, patch); r.Code != http.StatusPreconditionRequired {
        t.Fatalf("PATCH without If-Match: %d", r.Code)
    }
    if r := e.Do("PATCH", path, map[string]any{"name": "Second"}, patch, testkit.Header("If-Match", \`"v999"\`)); r.Code != http.StatusPreconditionFailed {
        t.Fatalf("PATCH with a stale If-Match: %d", r.Code)
    }
    updated := e.Do("PATCH", path, map[string]any{"name": "Second", "status": "archived"}, patch, testkit.Header("If-Match", tag))
    if updated.Code != http.StatusOK || updated.JSON()["name"] != "Second" || updated.JSON()["version"] != float64(2) {
        t.Fatalf("patch: %d %s", updated.Code, updated.Body)
    }
    tag = etagOf(t, updated)
    if r := e.Do("PATCH", path, map[string]any{"attributes": map[string]any{"no_such_field": 1}}, patch, testkit.Header("If-Match", tag)); r.Code != http.StatusUnprocessableEntity {
        t.Fatalf("unknown attribute: %d %s", r.Code, r.Body)
    }
${firstField ? `    if r := e.Do("PATCH", path, map[string]any{"attributes": map[string]any{"${firstField.name}": ${samples(firstField)[1]}}}, patch, testkit.Header("If-Match", tag)); r.Code != http.StatusUnprocessableEntity {
        t.Fatalf("invalid ${firstField.name}: %d %s", r.Code, r.Body)
    }
` : ''}${optional ? `    set := e.Do("PATCH", path, map[string]any{"attributes": map[string]any{"${optional.name}": ${samples(optional)[0]}}}, patch, testkit.Header("If-Match", tag))
    if set.Code != http.StatusOK || set.JSON()["attributes"].(map[string]any)["${optional.name}"] == nil {
        t.Fatalf("set ${optional.name}: %d %s", set.Code, set.Body)
    }
    cleared := e.Do("PATCH", path, map[string]any{"attributes": map[string]any{"${optional.name}": nil}}, patch, testkit.Header("If-Match", etagOf(t, set)))
    if _, still := cleared.JSON()["attributes"].(map[string]any)["${optional.name}"]; cleared.Code != http.StatusOK || still {
        t.Fatalf("clear ${optional.name}: %d %s", cleared.Code, cleared.Body)
    }
    tag = etagOf(t, cleared)
` : ''}
    if r := e.Do("DELETE", path, nil); r.Code != http.StatusPreconditionRequired {
        t.Fatalf("DELETE without If-Match: %d", r.Code)
    }
    if r := e.Do("DELETE", path, nil, testkit.Header("If-Match", tag)); r.Code != http.StatusNoContent {
        t.Fatalf("delete: %d %s", r.Code, r.Body)
    }
    if r := e.Do("GET", path, nil); r.Code != http.StatusNotFound {
        t.Fatalf("get after delete: %d", r.Code)
    }
    for _, step := range []struct {
        action string
        want   int
    }{
        {"${id}.create", 1}, {"${id}.update", ${optional ? 3 : 1}}, {"${id}.delete", 1},
    } {
        var count int
        err := e.Pool.QueryRow(t.Context(), "SELECT count(*) FROM core.audit_events WHERE actor_id = $1 AND target_type = $2 AND target_id = $3 AND action = $4 AND result = 'success'", e.Actor, "${id}", id, step.action).Scan(&count)
        if err != nil {
            t.Fatalf("read audit for %s: %v", step.action, err)
        }
        if count != step.want {
            t.Errorf("audit %s: got %d successful entries, want %d", step.action, count, step.want)
        }
    }
}

func TestCreateValidation(t *testing.T) {
    e := newEnv(t, "${id}:read", "${id}:write")
    if r := e.Do("POST", "/api/v1${collection}", map[string]any{"name": "", "attributes": map[string]any{}}); r.Code != http.StatusUnprocessableEntity {
        t.Fatalf("empty name: %d %s", r.Code, r.Body)
    }
${required.length ? `    if r := e.Do("POST", "/api/v1${collection}", map[string]any{"name": "No fields", "attributes": map[string]any{}}); r.Code != http.StatusUnprocessableEntity {
        t.Fatalf("missing required fields: %d %s", r.Code, r.Body)
    }
` : ''}}

func TestPermissions(t *testing.T) {
    e := newEnv(t, "${id}:read")
    if r := e.Do("POST", "/api/v1${collection}", map[string]any{"name": "x", "attributes": map[string]any{}}); r.Code != http.StatusForbidden {
        t.Fatalf("create without ${id}:write: %d", r.Code)
    }
    if r := newEnv(t).Do("GET", "/api/v1${collection}", nil); r.Code != http.StatusForbidden {
        t.Fatalf("list without ${id}:read: %d", r.Code)
    }
}
`);

  const manifestTest = goSrc(`package backend

import (
    "testing"

    "github.com/hieunyit/webkit/go/module"
    "github.com/hieunyit/webkit/go/testkit"
)

// The manifest parses, matches the module and declares everything the module registers.
func TestManifest(t *testing.T) {
    p := New()
    m, err := module.ParseManifest(p.Manifest())
    if err != nil {
        t.Fatal(err)
    }
    if m.ID != p.Name() {
        t.Fatalf("manifest id %q != Name() %q", m.ID, p.Name())
    }
    for _, perm := range p.Permissions() {
        if !module.MatchCapability(m.Capabilities.Permissions, perm.Code) {
            t.Errorf("permission %s is not declared in capabilities.permissions", perm.Code)
        }
    }
    for _, a := range p.AuditActions() {
        if !module.MatchCapability(m.Capabilities.AuditActions, a.Code) {
            t.Errorf("audit action %s is not declared in capabilities.audit_actions", a.Code)
        }
    }
    if !m.Capabilities.AllowsRoute("${collection}") {
        t.Error("route ${collection} is not declared in capabilities.routes")
    }
}

// The migrations pass the guard the server applies before running them (schema ${id} only, no DO/EXECUTE...).
func TestMigrationsPassTheGuard(t *testing.T) {
    testkit.CheckPluginMigrations(t, New())
}
`);

  // ---------------------------------------------------------------- frontend
  const fieldDefs = JSON.stringify(
    fields.map((f) => ({ name: f.name, type: f.type, required: f.required, ...(f.type === 'enum' ? { values: f.values } : {}) })),
    null,
    2,
  );
  const fieldsTs = `// Custom fields of ${display} (generated from --fields). The server checks the same rules (backend/fields.go) and the
// OpenAPI schema ${P}Attributes describes them: change the three together.
import { z } from 'zod';
import type { components } from './api/schema';

export type Item = components['schemas']['${P}Item'];
export type FieldType = 'string' | 'integer' | 'number' | 'boolean' | 'enum';
export interface FieldDef {
  name: string;
  type: FieldType;
  required: boolean;
  values?: readonly string[];
}

export const FIELDS: readonly FieldDef[] = ${fieldDefs};

/** Form values: inputs hold text, checkboxes booleans. */
export interface FormValues {
  name: string;
  status: 'active' | 'archived';
  attributes: Record<string, string | boolean>;
}

const blank = (f: FieldDef) => (f.type === 'boolean' ? false : '');

export function emptyValues(): FormValues {
  return { name: '', status: 'active', attributes: Object.fromEntries(FIELDS.map((f) => [f.name, blank(f)])) };
}

export function toFormValues(item: Item): FormValues {
  const attrs = item.attributes as Record<string, unknown>;
  return {
    name: item.name,
    status: item.status,
    attributes: Object.fromEntries(
      FIELDS.map((f) => {
        const v = attrs[f.name];
        return [f.name, v === undefined || v === null ? blank(f) : f.type === 'boolean' ? Boolean(v) : String(v)];
      }),
    ),
  };
}

/** The attributes to send. Empty optional inputs are left out on create, and sent as null (removed) on edit. */
export function toAttributes(values: FormValues, forPatch: boolean): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const f of FIELDS) {
    const v = values.attributes[f.name];
    if (f.type === 'boolean') out[f.name] = Boolean(v);
    else if (typeof v === 'string' && v.trim() === '') {
      if (forPatch && !f.required) out[f.name] = null;
    } else if (f.type === 'integer' || f.type === 'number') out[f.name] = Number(v);
    else out[f.name] = typeof v === 'string' ? v.trim() : v;
  }
  return out;
}

/** The zod schema of the form; messages come from the plugin's i18n (validation.*). */
export function formSchema(t: (key: string) => string) {
  const attr = (f: FieldDef): z.ZodTypeAny => {
    if (f.type === 'boolean') return z.boolean();
    const empty = (v: string) => v.trim() === '';
    let s = z.string().refine((v) => !f.required || !empty(v), t('validation.required'));
    if (f.type === 'string') s = s.refine((v) => v.length <= 4000, t('validation.tooLong'));
    if (f.type === 'integer') s = s.refine((v) => empty(v) || /^-?\\d+$/.test(v.trim()), t('validation.integer'));
    if (f.type === 'number') s = s.refine((v) => empty(v) || Number.isFinite(Number(v)), t('validation.number'));
    if (f.type === 'enum') s = s.refine((v) => empty(v) || (f.values ?? []).includes(v), t('validation.choice'));
    return s;
  };
  return z.object({
    name: z.string().trim().min(1, t('validation.required')).max(120, t('validation.nameLength')),
    status: z.enum(['active', 'archived']),
    attributes: z.object(Object.fromEntries(FIELDS.map((f) => [f.name, attr(f)]))),
  });
}

/** Display text of a value in the list (choices and yes/no are translated, numbers localized). */
export function display(f: FieldDef, value: unknown, t: (key: string) => string, locale: string): string {
  if (value === undefined || value === null || value === '') return '—';
  if (f.type === 'boolean') return t(value ? 'boolean.true' : 'boolean.false');
  if (f.type === 'enum') return t(\`values.\${f.name}.\${String(value)}\`);
  if (f.type === 'integer' || f.type === 'number') return new Intl.NumberFormat(locale).format(Number(value));
  return String(value);
}
`;

  const fieldInput = `import { useTranslation } from 'react-i18next';
import type { UseFormReturn } from 'react-hook-form';
import { Checkbox, FormField, Input, Select } from '@hieunyit/webkit-ui';
import type { FieldDef, FormValues } from '../fields';

/** The input of one custom field, registered as attributes.<name> in the form. */
export function FieldInput({ field, form }: { field: FieldDef; form: UseFormReturn<FormValues> }) {
  const { t } = useTranslation('${id}');
  const label = t(\`fields.\${field.name}\`);
  const path = \`attributes.\${field.name}\` as const;
  const error = form.formState.errors.attributes?.[field.name]?.message;
  if (field.type === 'boolean') {
    return (
      <label className="flex items-center gap-2 text-[length:var(--wk-text-sm)]">
        <Checkbox {...form.register(path)} />
        {label}
      </label>
    );
  }
  return (
    <FormField label={label} required={field.required} error={typeof error === 'string' ? error : undefined}>
      {field.type === 'enum' ? (
        <Select {...form.register(path)}>
          <option value="">{field.required ? t('form.choose') : t('form.none')}</option>
          {(field.values ?? []).map((v) => (
            <option key={v} value={v}>
              {t(\`values.\${field.name}.\${v}\`)}
            </option>
          ))}
        </Select>
      ) : (
        <Input
          {...form.register(path)}
          inputMode={field.type === 'integer' ? 'numeric' : field.type === 'number' ? 'decimal' : undefined}
          maxLength={field.type === 'string' ? 4000 : undefined}
        />
      )}
    </FormField>
  );
}
`;

  const attrFilterUrl = filterable.map((f) => `  ${f.name}: { default: '', oneOf: ['', ${f.type === 'enum' ? f.values.map((v) => `'${v}'`).join(', ') : "'true', 'false'"}] },`).join('\n');
  const listPage = `import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useUrlPagination, useUrlState } from '@hieunyit/webkit-app';
import { createTypedClient, useAuth, usePermission } from '@hieunyit/webkit-core';
import { Badge, Button, ListPage as ListTemplate, RelativeTime, type ListFilter } from '@hieunyit/webkit-ui';
import { FIELDS, display, type Item } from '../fields';
import type { paths } from '../api/schema';
import { CreateDialog, EditDialog } from './ItemDialogs';

// Filters, sort, page and the open record live in the URL: a list can be shared and the back button works.
const URL_SPEC = {
  q: { default: '' },
  status: { default: '', oneOf: ['', 'active', 'archived'] },
${attrFilterUrl ? `${attrFilterUrl}\n` : ''}  order: { default: '' },
  page_token: { default: '' },
  item: { default: '' },
} as const;

export default function ListPage() {
  const { t, i18n } = useTranslation('${id}');
  const { api } = useAuth();
  const client = useMemo(() => createTypedClient<paths>(api), [api]);
  const canWrite = usePermission('${id}:write').allowed;
  const [url, setUrl] = useUrlState(URL_SPEC);
  const [creating, setCreating] = useState(false);

  const query = useQuery({
    queryKey: ['${id}', 'list', url.q, url.status, ${filterable.map((f) => `url.${f.name}, `).join('')}url.order, url.page_token],
    queryFn: () =>
      client.GET('${collection}', {
        query: {
          q: url.q.length >= 2 ? url.q : undefined,
          status: (url.status || undefined) as 'active' | 'archived' | undefined,
${filterable.map((f) => `          'attrs.${f.name}': (url.${f.name} || undefined) as never,`).join('\n')}${filterable.length ? '\n' : ''}          order_by: url.order || undefined,
          include_total: true,
          page_token: url.page_token || undefined,
        },
      }),
  });
  const paging = useUrlPagination(url.page_token, setUrl as never, query.data?.next_page_token);

  const columns = useMemo(
    () => [
      { id: 'name', accessorKey: 'name', header: t('fields.name'), cell: ({ row }: { row: { original: Item } }) => <span className="font-medium">{row.original.name}</span> },
      {
        id: 'status',
        accessorKey: 'status',
        header: t('fields.status'),
        cell: ({ row }: { row: { original: Item } }) => (
          <Badge variant={row.original.status === 'active' ? 'success' : 'default'} dot>
            {t(\`status.\${row.original.status}\`)}
          </Badge>
        ),
      },
      ...FIELDS.map((f) => ({
        id: f.name,
        header: t(\`fields.\${f.name}\`),
        enableSorting: false,
        meta: { hideOnMobile: true }, // shown in the edit dialog
        cell: ({ row }: { row: { original: Item } }) => display(f, (row.original.attributes as Record<string, unknown>)[f.name], t, i18n.language),
      })),${directory ? `
      {
        id: 'owner',
        header: t('fields.owner'),
        enableSorting: false,
        meta: { hideOnMobile: true },
        // owner_name: read by the backend through the Directory SDK (iam.directory); null when it cannot be read
        cell: ({ row }: { row: { original: Item } }) => row.original.owner_name ?? '—',
      },` : ''}
      {
        id: 'updated_at',
        accessorKey: 'updated_at',
        header: t('fields.updated_at'),
        meta: { nowrap: true, hideOnMobile: true },
        cell: ({ row }: { row: { original: Item } }) => <RelativeTime value={row.original.updated_at} />,
      },
    ],
    [t, i18n.language],
  );

  const filters: ListFilter[] = [
    {
      key: 'status',
      label: t('fields.status'),
      value: url.status,
      options: [
        { value: 'active', label: t('status.active') },
        { value: 'archived', label: t('status.archived') },
      ],
      onChange: (v) => setUrl({ status: v, page_token: '' }),
    },
${filterable
  .map(
    (f) => `    {
      key: '${f.name}',
      label: t('fields.${f.name}'),
      value: url.${f.name},
      options: ${f.type === 'enum' ? `[${f.values.map((v) => `{ value: '${v}', label: t('values.${f.name}.${v}') }`).join(', ')}]` : "[{ value: 'true', label: t('boolean.true') }, { value: 'false', label: t('boolean.false') }]"},
      onChange: (v) => setUrl({ ${f.name}: v, page_token: '' }),
    },`,
  )
  .join('\n')}${filterable.length ? '\n' : ''}  ];
  const clear = () => setUrl({ q: '', status: '', ${filterable.map((f) => `${f.name}: '', `).join('')}page_token: '' });

  return (
    <>
      <ListTemplate
        title={t('title')}
        description={t('description')}
        searchValue={url.q}
        onSearchChange={(v) => setUrl({ q: v, page_token: '' }, { replace: true })}
        searchPlaceholder={t('searchPlaceholder')}
        filters={filters}
        onClearAllFilters={clear}
        primaryAction={
          <Button disabledReason={canWrite ? undefined : t('requiresWrite')} onClick={() => setCreating(true)}>
            {t('actions.create')}
          </Button>
        }
        tableProps={{
          tableId: '${id}.list',
          data: query.data?.items ?? [],
          columns,
          isLoading: query.isLoading,
          error: query.error,
          onRetry: () => void query.refetch(),
          getRowLabel: (it: Item) => it.name,
          onRowClick: (it: Item) => setUrl({ item: it.id }),
          totalSize: query.data?.total_size,
          orderBy: url.order,
          onOrderByChange: (v: string) => setUrl({ order: v, page_token: '' }),
          emptyTitle: t('states.empty'),
          emptyDescription: canWrite ? t('states.emptyHint') : undefined,
          onCreate: canWrite ? () => setCreating(true) : undefined,
          createLabel: t('actions.create'),
          onClearFilters: clear,
          hasPrevPage: paging.hasPrevPage,
          hasNextPage: paging.hasNextPage,
          onPrevPage: paging.onPrevPage,
          onNextPage: paging.onNextPage,
        }}
      />
      <CreateDialog open={creating} onClose={() => setCreating(false)} />
      <EditDialog itemId={url.item} canWrite={canWrite} onClose={() => setUrl({ item: '' })} />
    </>
  );
}
`;

  const dialogs = `import { useEffect, useMemo, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { createTypedClient, useAuth } from '@hieunyit/webkit-core';
import {
  Button,
  ConfirmDialog,
  FormDialog,
  FormErrorSummary,
  FormField,
  Input,
  Select,
  applyProblemErrorsToForm,
  useConflict412,
  useIdempotencyKey,
  useWebkitForm,
  versionIfMatch,
} from '@hieunyit/webkit-ui';
import { FIELDS, emptyValues, formSchema, toAttributes, toFormValues, type FormValues, type Item } from '../fields';
import type { paths } from '../api/schema';
import { FieldInput } from './FieldInput';

const FIELD_PATHS = ['name', 'status', ...FIELDS.map((f) => \`attributes.\${f.name}\`)];

function useClient() {
  const { api } = useAuth();
  return useMemo(() => createTypedClient<paths>(api), [api]);
}

function useItemForm() {
  const { t } = useTranslation('${id}');
  const schema = useMemo(() => formSchema(t), [t]);
  return useWebkitForm<FormValues>(schema as never, { defaultValues: emptyValues() });
}

function Fields({ form, withStatus }: { form: ReturnType<typeof useItemForm>; withStatus: boolean }) {
  const { t } = useTranslation('${id}');
  return (
    <>
      <FormField label={t('fields.name')} required error={form.formState.errors.name?.message}>
        <Input {...form.register('name')} maxLength={120} autoFocus />
      </FormField>
      {withStatus && (
        <FormField label={t('fields.status')}>
          <Select {...form.register('status')}>
            <option value="active">{t('status.active')}</option>
            <option value="archived">{t('status.archived')}</option>
          </Select>
        </FormField>
      )}
      {FIELDS.map((f) => (
        <FieldInput key={f.name} field={f} form={form} />
      ))}
    </>
  );
}

/** POST ${collection} with an Idempotency-Key (a double click creates one record). */
export function CreateDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useTranslation('${id}');
  const client = useClient();
  const qc = useQueryClient();
  const form = useItemForm();
  const idem = useIdempotencyKey(open);
  const [errors, setErrors] = useState<string[]>([]);
  useEffect(() => {
    if (open) {
      form.reset(emptyValues());
      setErrors([]);
    }
  }, [open, form]);

  const onSubmit = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await client.POST('${collection}', {
        body: { name: values.name.trim(), attributes: toAttributes(values, false) as Item['attributes'] },
        idempotencyKey: idem.key,
      });
      onClose();
      await qc.invalidateQueries({ queryKey: ['${id}', 'list'] });
    } catch (err) {
      setErrors(applyProblemErrorsToForm(err, form.setError, FIELD_PATHS as never));
    }
  });

  return (
    <FormDialog
      open={open}
      onClose={onClose}
      title={t('actions.create')}
      isSubmitting={form.formState.isSubmitting}
      isDirty={form.formState.isDirty}
      submitLabel={t('actions.save')}
      onSubmit={onSubmit}
    >
      <FormErrorSummary errors={errors} />
      <Fields form={form} withStatus={false} />
    </FormDialog>
  );
}

/**
 * The record of ?item=<id>: loaded with GET (so a shared link opens it), edited with PATCH + If-Match (412 shows the
 * standard compare dialog of webkit-ui), deleted with DELETE + If-Match after a confirmation.
 */
export function EditDialog({ itemId, canWrite, onClose }: { itemId: string; canWrite: boolean; onClose: () => void }) {
  const { t } = useTranslation('${id}');
  const client = useClient();
  const qc = useQueryClient();
  const form = useItemForm();
  const [errors, setErrors] = useState<string[]>([]);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [deleteError, setDeleteError] = useState<string>();
  const [deleting, setDeleting] = useState(false);
  const item = useQuery({
    queryKey: ['${id}', 'item', itemId],
    queryFn: () => client.GET('${collection}/{item_id}', { path: { item_id: itemId } }),
    enabled: Boolean(itemId),
  });
  const conflict = useConflict412<FormValues>({
    form,
    loadLatest: async () => {
      const latest = await client.GET('${collection}/{item_id}', { path: { item_id: itemId } });
      return { values: toFormValues(latest), etag: versionIfMatch(latest.version) };
    },
    fieldLabels: Object.fromEntries(FIELD_PATHS.map((p) => [p, t(\`fields.\${p.replace('attributes.', '')}\`)])),
  });
  const { begin } = conflict;
  useEffect(() => {
    if (!item.data) return;
    form.reset(toFormValues(item.data));
    begin(versionIfMatch(item.data.version));
    setErrors([]);
  }, [item.data, form, begin]);

  const refresh = () => qc.invalidateQueries({ queryKey: ['${id}'] });
  const onSubmit = form.handleSubmit(async (values) => {
    setErrors([]);
    try {
      await client.PATCH('${collection}/{item_id}', {
        path: { item_id: itemId },
        body: { name: values.name.trim(), status: values.status, attributes: toAttributes(values, true) as never },
        ifMatch: conflict.ifMatch,
      });
      onClose();
      await refresh();
    } catch (err) {
      if (await conflict.handle(err)) return;
      setErrors(applyProblemErrorsToForm(err, form.setError, FIELD_PATHS as never));
    }
  });
  const remove = async () => {
    if (!item.data) return;
    setDeleting(true);
    setDeleteError(undefined);
    try {
      await client.DELETE('${collection}/{item_id}', { path: { item_id: itemId }, ifMatch: versionIfMatch(item.data.version) });
      setConfirmDelete(false);
      onClose();
      await refresh();
    } catch {
      setDeleteError(t('states.deleteError'));
    } finally {
      setDeleting(false);
    }
  };

  const open = Boolean(itemId);
  return (
    <>
      <FormDialog
        open={open && !confirmDelete}
        onClose={onClose}
        title={item.data?.name ?? t('actions.edit')}
        isSubmitting={form.formState.isSubmitting}
        isDirty={form.formState.isDirty}
        submitLabel={t('actions.save')}
        submitDisabled={!canWrite || !item.data}
        onSubmit={onSubmit}
        conflict={conflict}
        footerHint={
          canWrite && item.data ? (
            <Button type="button" variant="ghost" className="text-[var(--wk-danger)]" onClick={() => setConfirmDelete(true)}>
              {t('actions.delete')}
            </Button>
          ) : undefined
        }
      >
        {item.isLoading ? (
          <p className="text-[var(--wk-muted-fg)]">{t('states.loading')}</p>
        ) : item.error ? (
          <p role="alert">{t('states.loadError')}</p>
        ) : (
          <fieldset disabled={!canWrite} className="space-y-4">
            <FormErrorSummary errors={errors} />
            <Fields form={form} withStatus />
          </fieldset>
        )}
      </FormDialog>
      <ConfirmDialog
        open={open && confirmDelete}
        onClose={() => setConfirmDelete(false)}
        onConfirm={remove}
        title={t('actions.delete')}
        description={t('actions.deleteConfirm', { name: item.data?.name ?? '' })}
        confirmLabel={t('actions.delete')}
        danger
        loading={deleting}
        error={deleteError}
      />
    </>
  );
}
`;

  const i18n = (lang) => {
    const vi = lang === 'vi';
    return (
      JSON.stringify(
        {
          nav: { [id]: display },
          title: display,
          description: vi ? `Danh sách ${display}. Bấm một dòng để xem và sửa.` : `${display} records. Click a row to view and edit.`,
          searchPlaceholder: vi ? 'Tìm theo tên' : 'Search by name',
          requiresWrite: vi ? `Cần quyền ${id}:write` : `Requires ${id}:write`,
          fields: {
            name: vi ? 'Tên' : 'Name',
            status: vi ? 'Trạng thái' : 'Status',
            updated_at: vi ? 'Cập nhật' : 'Updated',
            ...(directory ? { owner: vi ? 'Người tạo' : 'Owner' } : {}),
            ...Object.fromEntries(fields.map((f) => [f.name, f.label[lang]])),
          },
          status: { active: vi ? 'Đang dùng' : 'Active', archived: vi ? 'Đã lưu trữ' : 'Archived' },
          boolean: { true: vi ? 'Có' : 'Yes', false: vi ? 'Không' : 'No' },
          values: valueLabels(lang),
          form: { choose: vi ? 'Chọn…' : 'Choose…', none: vi ? '(Trống)' : '(None)' },
          actions: {
            create: vi ? 'Thêm mới' : 'Create',
            edit: vi ? 'Sửa' : 'Edit',
            save: vi ? 'Lưu' : 'Save',
            delete: vi ? 'Xoá' : 'Delete',
            deleteConfirm: vi ? 'Xoá "{{name}}"? Không hoàn tác được.' : 'Delete "{{name}}"? This cannot be undone.',
          },
          validation: {
            required: vi ? 'Bắt buộc' : 'Required',
            nameLength: vi ? 'Tối đa 120 ký tự' : 'At most 120 characters',
            tooLong: vi ? 'Tối đa 4000 ký tự' : 'At most 4000 characters',
            integer: vi ? 'Nhập số nguyên' : 'Enter a whole number',
            number: vi ? 'Nhập một số' : 'Enter a number',
            choice: vi ? 'Chọn một giá trị trong danh sách' : 'Choose a value from the list',
          },
          states: {
            loading: vi ? 'Đang tải…' : 'Loading…',
            loadError: vi ? 'Không tải được bản ghi. Có thể nó đã bị xoá.' : 'Could not load the record. It may have been deleted.',
            empty: vi ? `Chưa có ${display}` : `No ${display} yet`,
            emptyHint: vi ? 'Bấm "Thêm mới" để tạo bản ghi đầu tiên.' : 'Click "Create" to add the first record.',
            deleteError: vi ? 'Không xoá được. Có thể ai đó vừa sửa bản ghi này; hãy mở lại và thử lại.' : 'Could not delete. Someone may have just changed it; reopen it and try again.',
          },
        },
        null,
        2,
      ) + '\n'
    );
  };

  const directoryGo = goSrc(`package backend

// Owner names through the Directory SDK (docs/en/guides/core-api/directory.md): plugin.yaml declares
// capabilities.use: [iam.directory] (core_api.users_public + users_directory, no e-mail), so the plugin role may read
// user names; module.UserNames reads every owner of a page in one batched query (chunks of
// module.DirectoryMaxBatch ids), never one query per row.

import (
    "context"

    "github.com/google/uuid"

    "github.com/hieunyit/webkit/go/module"
)

// ownerOf is the user who makes the request (nil for a service account): the owner of a new record.
func ownerOf(ctx context.Context) *uuid.UUID {
    if a, ok := module.ActorFrom(ctx); ok && a.SubjectType == "user" && a.ID != uuid.Nil {
        return &a.ID
    }
    return nil
}

// withOwnerNames sets OwnerName on every item whose owner the directory knows. The directory exists for an isolated
// plugin only (Deps.Directory is zero for a trusted plugin and in testkit.NewWithDB): there the names stay null. A
// directory error (e.g. the approval of iam.directory was withdrawn: module.ErrPermissionDenied) is returned.
func withOwnerNames(ctx context.Context, dir module.Directory, items []Item) error {
    if !dir.Available() {
        return nil
    }
    ids := make([]uuid.UUID, 0, len(items))
    for _, it := range items {
        if it.OwnerID != nil {
            ids = append(ids, *it.OwnerID)
        }
    }
    if len(ids) == 0 {
        return nil
    }
    names, err := module.UserNames(ctx, dir.Users, ids)
    if err != nil {
        return err
    }
    for i := range items {
        if items[i].OwnerID == nil {
            continue
        }
        if name, ok := names[*items[i].OwnerID]; ok {
            items[i].OwnerName = &name
        }
    }
    return nil
}

// withOwnerName is withOwnerNames for one item.
func (m *Module) withOwnerName(ctx context.Context, it Item) (Item, error) {
    items := []Item{it}
    err := withOwnerNames(ctx, m.deps.Directory, items)
    return items[0], err
}
`);
  const directoryTest = goSrc(`package backend

import (
    "context"
    "errors"
    "testing"

    "github.com/google/uuid"

    "github.com/hieunyit/webkit/go/module"
    "github.com/hieunyit/webkit/go/module/moduletest"
)

// Owner names come from the Directory SDK, here its in-memory fake (moduletest.NewDirectory): no database needed.
func TestOwnerNames(t *testing.T) {
    ctx := context.Background()
    dir := moduletest.NewDirectory()
    an := dir.AddUser("Nguyễn Văn An")
    gone := uuid.New() // not (or no longer) in the directory
    items := []Item{{OwnerID: &an.ID}, {OwnerID: &an.ID}, {OwnerID: &gone}, {}}
    if err := withOwnerNames(ctx, dir.Directory(), items); err != nil {
        t.Fatal(err)
    }
    if items[0].OwnerName == nil || *items[0].OwnerName != an.Name || items[1].OwnerName == nil {
        t.Fatalf("owner names not set: %+v", items)
    }
    if items[2].OwnerName != nil || items[3].OwnerName != nil {
        t.Fatalf("unknown or missing owner must stay null: %+v", items[2:])
    }
    if dir.Calls() != 1 {
        t.Fatalf("%d directory calls for one page, want 1 (batched)", dir.Calls())
    }
}

func TestOwnerNamesWithoutDirectory(t *testing.T) {
    items := []Item{{OwnerID: new(uuid.UUID)}}
    // Deps.Directory is zero outside an isolated plugin: no names, no error.
    if err := withOwnerNames(context.Background(), module.Directory{}, items); err != nil || items[0].OwnerName != nil {
        t.Fatalf("got %v, %+v", err, items[0])
    }
}

func TestOwnerNamesPermissionDenied(t *testing.T) {
    dir := moduletest.NewDirectory()
    an := dir.AddUser("An")
    dir.Deny("users_directory", "users_public") // what the plugin role sees without an approved iam.directory
    err := withOwnerNames(context.Background(), dir.Directory(), []Item{{OwnerID: &an.ID}})
    if !errors.Is(err, module.ErrPermissionDenied) {
        t.Fatalf("got %v, want module.ErrPermissionDenied", err)
    }
}
`);

  return {
    [`api/${id}.openapi.yaml`]: spec,
    [`backend/migrations/${migrationName}`]: `-- +goose Up
-- Custom fields (attributes) and the index of the default sort. Every object is qualified with the schema ${id}:
-- the server refuses any other migration of a plugin.
ALTER TABLE ${id}.${id} ADD COLUMN attributes jsonb NOT NULL DEFAULT '{}'::jsonb;${directory ? `
-- The user who created the record (core user id; no foreign key: core.* is out of reach of the plugin role).
ALTER TABLE ${id}.${id} ADD COLUMN owner_id uuid;` : ''}
CREATE INDEX IF NOT EXISTS ${id}_created_idx ON ${id}.${id} (created_at DESC, id);

-- +goose Down
DROP INDEX IF EXISTS ${id}.${id}_created_idx;${directory ? `
ALTER TABLE ${id}.${id} DROP COLUMN owner_id;` : ''}
ALTER TABLE ${id}.${id} DROP COLUMN attributes;
`,
    'backend/plugin.go': pluginGo,
    'backend/handlers.go': handlersGo,
    'backend/fields.go': fieldsGo,
    'backend/plugin_test.go': manifestTest,
    'backend/crud_test.go': crudTest,
    ...(directory ? { 'backend/directory.go': directoryGo, 'backend/directory_test.go': directoryTest } : {}),
    'frontend/index.ts': `import { defineModule } from '@hieunyit/webkit-core';

export default defineModule({
  id: '${id}',
  routes: [{ path: '${collection}', title: 'title', page: () => import('./pages/ListPage'), permission: '${id}:read' }],
  nav: [{ section: 'main', label: 'nav.${id}', icon: 'server', to: '${collection}', permission: '${id}:read', order: 30 }],
  i18n: { vi: () => import('./i18n/vi.json'), en: () => import('./i18n/en.json') },
});
`,
    'frontend/fields.ts': fieldsTs,
    'frontend/pages/FieldInput.tsx': fieldInput,
    'frontend/pages/ListPage.tsx': listPage,
    'frontend/pages/ItemDialogs.tsx': dialogs,
    'frontend/i18n/vi.json': i18n('vi'),
    'frontend/i18n/en.json': i18n('en'),
    'frontend/package.json':
      JSON.stringify(
        {
          name: `@webkit-plugin/${id}`,
          private: true,
          version: '0.1.0',
          type: 'module',
          main: './index.ts',
          types: './index.ts',
          exports: { '.': './index.ts' },
          peerDependencies: {
            '@hieunyit/webkit-app': '^1.0.0',
            '@hieunyit/webkit-core': '^1.0.0',
            '@hieunyit/webkit-ui': '^1.0.0',
            '@tanstack/react-query': '^5.0.0',
            react: '^18.3.1',
            'react-hook-form': '^7.0.0',
            'react-i18next': '^16.6.6',
            zod: '^4.6.7',
          },
        },
        null,
        2,
      ) + '\n',
    'README.md': `# Plugin \`${id}\` (CRUD sample)

Generated with \`webkit-plugin new ${id} --crud\`${fields.length ? ` and ${fields.length} custom field(s)` : ''}. It passes the repo gates as generated:
\`make plugin-check\`, gofmt/golangci-lint, Spectral, and its own tests (\`backend/crud_test.go\` runs on \`WEBKIT_TEST_DB\`
and checks every response against \`api/${id}.openapi.yaml\`).

| Path | What |
|---|---|
| \`api/${id}.openapi.yaml\` | the API: list (page_size/page_token, q, order_by, filters), create, get, JSON Merge Patch and delete with If-Match |
| \`backend/handlers.go\` | the handlers; every write goes through \`module.Write\` (one transaction with its audit record) |
| \`backend/fields.go\` | checks of the custom fields, stored in the jsonb column \`attributes\` |
| \`backend/migrations/\` | schema \`${id}\` only (the server refuses anything else) |
| \`frontend/pages/ListPage.tsx\` | list with search, filters, sort and pages in the URL; a row opens the record (\`?item=<id>\`) |
| \`frontend/pages/ItemDialogs.tsx\` | create, edit (412 compare dialog) and delete |
| \`frontend/fields.ts\` | the custom fields on the web side: form rules and display |
${directory ? `| \`backend/directory.go\` | owner of each record and its name through the Directory SDK (\`capabilities.use: [iam.directory]\`, \`module.UserNames\`: one batched read per page); tested with \`moduletest.NewDirectory\` |
` : ''}
A custom field is declared in three places that must agree: \`backend/fields.go\`, \`${P}Attributes\` in the spec, and
\`frontend/fields.ts\` (+ its labels in \`frontend/i18n\`). Review permissions, scopes and business rules before production use.
Run \`make plugin-sync\` after changing the manifest or the spec.

The plugin ships with \`default_enabled: false\`: after the first deploy it is off (menu hidden, routes answer 404 \`plugin_disabled\`) until a super admin enables it in System › Plugins.
`,
  };
}
