package repo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ronannnn/infra/data/query"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

type CatalogResult[T any] struct {
	Items    []T            `json:"items"`
	PageInfo query.PageInfo `json:"pageInfo"`
	Total    *int64         `json:"total,omitempty"`
}

type ColumnCapability struct {
	View   bool `json:"view"`
	Create bool `json:"create"`
	Edit   bool `json:"edit"`
	Export bool `json:"export"`
	Filter bool `json:"filter"`
	Sort   bool `json:"sort"`
}

type ResourcePermission struct {
	Resource      string                      `json:"resource"`
	Controlled    bool                        `json:"controlled"`
	RowControlled bool                        `json:"rowControlled"`
	Actions       map[string]bool             `json:"actions"`
	Columns       map[string]ColumnCapability `json:"columns"`
}

type catalogField struct {
	query.Field
	Column    string
	UTCStored bool
}

type catalogSchema struct {
	Table  string
	Fields map[string]catalogField
	Order  []string
}

type catalogSchemaOptions struct {
	OmitFields     []string
	NonQueryFields []string
	EnumFields     map[string][]string
}

var (
	identRegexp   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	utcColumns    = map[string]bool{"started_at": true, "finished_at": true, "occurred_at": true, "last_synced_at": true, "last_health_checked_at": true, "sent_at": true, "recovery_started_at": true, "unhealthy_since": true}
	stringOps     = []string{"eq", "ne", "contains", "not_contains", "starts_with", "ends_with", "in", "not_in", "is_null", "is_not_null", "is_empty", "is_not_empty"}
	enumOps       = []string{"eq", "ne", "in", "not_in", "is_null", "is_not_null"}
	boolOps       = []string{"eq", "ne", "is_null", "is_not_null"}
	numberOps     = []string{"eq", "ne", "gt", "gte", "lt", "lte", "between", "in", "not_in", "is_null", "is_not_null"}
	datetimeOps   = []string{"eq", "ne", "gt", "gte", "lt", "lte", "between", "is_null", "is_not_null"}
	namingDefault = schema.NamingStrategy{}
)

func describeCatalog[T schema.Tabler](opts catalogSchemaOptions) *catalogSchema {
	var zero T
	omit := map[string]bool{"deletedAt": true}
	for _, f := range opts.OmitFields {
		omit[f] = true
	}
	nonQuery := map[string]bool{}
	for _, f := range opts.NonQueryFields {
		nonQuery[f] = true
	}
	out := &catalogSchema{
		Table:  zero.TableName(),
		Fields: map[string]catalogField{},
	}
	var walk func(reflect.Type)
	walk = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return
		}
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			if !sf.IsExported() {
				continue
			}
			if sf.Anonymous {
				walk(sf.Type)
				continue
			}
			key := strings.Split(sf.Tag.Get("json"), ",")[0]
			if key == "" || key == "-" || omit[key] {
				continue
			}
			if _, exists := out.Fields[key]; exists {
				continue
			}
			col := gormColumnName(sf)
			ft := sf.Type
			nullable := ft.Kind() == reflect.Pointer
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			fieldType, ops := classifyCatalogField(ft)
			if enumVals, ok := opts.EnumFields[key]; ok {
				fieldType = "enum"
				ops = enumOps
				_ = enumVals
			}
			queryable := !nonQuery[key] && fieldType != "opaque" && fieldType != "json" && identRegexp.MatchString(col)
			var exposedOps []string
			if queryable {
				exposedOps = slices.Clone(ops)
			}
			cf := catalogField{
				Field: query.Field{
					Key:        key,
					Type:       fieldType,
					Nullable:   nullable,
					Operators:  exposedOps,
					Enum:       slices.Clone(opts.EnumFields[key]),
					Readable:   true,
					Filterable: queryable,
					Sortable:   queryable && fieldType != "boolean",
				},
				Column:    col,
				UTCStored: utcColumns[col],
			}
			out.Fields[key] = cf
			out.Order = append(out.Order, key)
		}
	}
	walk(reflect.TypeOf(zero))
	return out
}

func gormColumnName(sf reflect.StructField) string {
	gormTag := sf.Tag.Get("gorm")
	for _, part := range strings.Split(gormTag, ";") {
		if strings.HasPrefix(part, "column:") {
			return strings.TrimPrefix(part, "column:")
		}
	}
	return namingDefault.ColumnName("", sf.Name)
}

func classifyCatalogField(t reflect.Type) (string, []string) {
	if t == reflect.TypeFor[time.Time]() {
		return "datetime", datetimeOps
	}
	switch t.Kind() {
	case reflect.String:
		return "string", stringOps
	case reflect.Bool:
		return "boolean", boolOps
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return "integer", numberOps
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "unsigned", numberOps
	case reflect.Float32, reflect.Float64:
		return "number", numberOps
	default:
		return "opaque", nil
	}
}

func (s *catalogSchema) metadata() *query.Metadata {
	fields := make([]query.Field, 0, len(s.Order))
	for _, key := range s.Order {
		fields = append(fields, s.Fields[key].Field)
	}
	return &query.Metadata{
		Fields:          fields,
		Relations:       []query.RelationMetadata{},
		PaginationModes: []string{"offset"},
		MaxPageSize:     500,
	}
}

func (s *catalogSchema) permission(resource string, mutable bool) *ResourcePermission {
	cols := make(map[string]ColumnCapability, len(s.Order))
	for _, key := range s.Order {
		f := s.Fields[key]
		editable := mutable && key != "id" && key != "createdAt" && key != "updatedAt" && key != "version" && key != "createdBy" && key != "updatedBy"
		cols[key] = ColumnCapability{
			View:   f.Readable,
			Create: editable,
			Edit:   editable,
			Export: f.Readable,
			Filter: f.Filterable,
			Sort:   f.Sortable,
		}
	}
	return &ResourcePermission{
		Resource:   resource,
		Controlled: false,
		Actions: map[string]bool{
			"view":   true,
			"create": mutable,
			"edit":   mutable,
			"delete": mutable,
			"export": true,
		},
		Columns: cols,
	}
}

var (
	serverSchema = describeCatalog[model.ServerRow](catalogSchemaOptions{
		NonQueryFields: []string{"protection"},
		EnumFields: map[string][]string{
			"publishMode":   {"auto", "manual"},
			"status":        {"healthy", "error", "pending"},
			"healthStatus":  {"unknown", "healthy", "degraded", "unhealthy"},
			"authType":      {"none", "static_headers", "oauth2_client_credentials"},
			"transportType": {"streamable_http", "sse", "auto", "openapi"},
		},
	})
	toolSchema = describeCatalog[model.ToolRow](catalogSchemaOptions{
		NonQueryFields: []string{"definition"},
	})
	virtualMCPSchema = describeCatalog[model.VirtualMCPRow](catalogSchemaOptions{
		NonQueryFields: []string{"protection", "sourceCount", "configuredToolCount", "effectiveToolCount", "invalidCount"},
	})
	virtualMCPToolSchema = describeCatalog[model.VirtualMCPToolRow](catalogSchemaOptions{
		NonQueryFields: []string{"reason"},
	})
	toolChangeSchema = describeCatalog[model.ToolCatalogRevision](catalogSchemaOptions{
		OmitFields:     []string{"snapshot", "changes", "notificationNextAt", "notificationPublished"},
		NonQueryFields: []string{},
		EnumFields: map[string][]string{
			"status":             {"pending", "published", "superseded"},
			"notificationStatus": {"skipped", "unchanged", "disabled", "queued", "sending", "sent", "failed"},
		},
	})
	toolCallSchema = describeCatalog[model.ToolCallRow](catalogSchemaOptions{
		EnumFields: map[string][]string{
			"status": {"rejected", "running", "success", "tool_error", "gateway_error", "timeout", "cancelled", "interrupted", "input_required"},
			"phase":  {"validate", "queue", "connect", "execute"},
		},
	})
	syncRecordSchema = describeCatalog[model.ToolSyncRecord](catalogSchemaOptions{
		EnumFields: map[string][]string{
			"trigger": {"create", "update", "manual", "scheduled"},
			"status":  {"running", "success", "error", "cancelled", "interrupted"},
		},
	})
	healthEventSchema = describeCatalog[model.ServerHealthEvent](catalogSchemaOptions{
		EnumFields: map[string][]string{
			"eventType":    {"check", "initial_result", "degraded", "unhealthy", "recovered", "config_reset", "monitor_paused", "monitor_resumed"},
			"source":       {"manual", "scheduled", "sync", "config"},
			"checkOutcome": {"success", "failure"},
			"toStatus":     {"unknown", "healthy", "degraded", "unhealthy"},
		},
	})
	notificationSchema = describeCatalog[model.Notification](catalogSchemaOptions{
		OmitFields:     []string{"dedupeKey", "nextAt"},
		NonQueryFields: []string{"recipients"},
	})
	alertSchema = describeCatalog[model.AlertTableRow](catalogSchemaOptions{
		OmitFields: []string{"clearSince", "lastQueuedAt", "runID"},
	})
	apiKeySchema = describeCatalog[model.APIKey](catalogSchemaOptions{
		NonQueryFields: []string{"allowedScopes", "allowedServerIds", "allowedTools"},
	})
	accessPolicySchema = describeCatalog[model.AccessPolicy](catalogSchemaOptions{
		EnumFields: map[string][]string{
			"effect": {"allow", "deny"},
		},
	})
	taskSchema = describeCatalog[model.MCPTask](catalogSchemaOptions{
		OmitFields: []string{"resultJson"},
		EnumFields: map[string][]string{
			"status": {"working", "input_required", "completed", "failed", "cancelled"},
		},
	})
)

func ResourceMetadata(resource string) (*query.Metadata, bool) {
	s, _, ok := lookupCatalogSchema(resource)
	if !ok {
		return nil, false
	}
	return s.metadata(), true
}

func ResourcePermissions(resource string) (*ResourcePermission, bool) {
	s, mutable, ok := lookupCatalogSchema(resource)
	if !ok {
		return nil, false
	}
	return s.permission(resource, mutable), true
}

func lookupCatalogSchema(resource string) (*catalogSchema, bool, bool) {
	switch resource {
	case "mcp-servers", "servers":
		return serverSchema, true, true
	case "mcp-tools", "tools":
		return toolSchema, false, true
	case "virtual-mcps":
		return virtualMCPSchema, true, true
	case "virtual-mcp-tools":
		return virtualMCPToolSchema, false, true
	case "tool-changes":
		return toolChangeSchema, false, true
	case "tool-call-records":
		return toolCallSchema, false, true
	case "sync-records":
		return syncRecordSchema, false, true
	case "health-events":
		return healthEventSchema, false, true
	case "notifications":
		return notificationSchema, false, true
	case "alerts":
		return alertSchema, false, true
	case "api-keys", "mcp-api-keys":
		return apiKeySchema, true, true
	case "access-policies", "mcp-access-policies":
		return accessPolicySchema, true, true
	case "tasks", "mcp-tasks":
		return taskSchema, false, true
	default:
		return nil, false, false
	}
}

type sqlPredicate struct {
	SQL  string
	Args []any
}

func (d sqlDialect) compileCatalogFilter(s *catalogSchema, f *query.Filter, path string) (sqlPredicate, error) {
	if f == nil {
		return sqlPredicate{SQL: "1 = 1"}, nil
	}
	if f.Relation != "" || f.Some != nil || f.None != nil || f.Exists != nil {
		return sqlPredicate{}, query.Invalid(path, "relation", "当前资源不支持关联过滤")
	}
	if f.And != nil {
		parts := make([]sqlPredicate, 0, len(f.And))
		for i := range f.And {
			p, err := d.compileCatalogFilter(s, &f.And[i], fmt.Sprintf("%s.and[%d]", path, i))
			if err != nil {
				return sqlPredicate{}, err
			}
			parts = append(parts, p)
		}
		return joinSQL("AND", parts), nil
	}
	if f.Or != nil {
		parts := make([]sqlPredicate, 0, len(f.Or))
		for i := range f.Or {
			p, err := d.compileCatalogFilter(s, &f.Or[i], fmt.Sprintf("%s.or[%d]", path, i))
			if err != nil {
				return sqlPredicate{}, err
			}
			parts = append(parts, p)
		}
		return joinSQL("OR", parts), nil
	}
	if f.Not != nil {
		inner, err := d.compileCatalogFilter(s, f.Not, path+".not")
		if err != nil {
			return sqlPredicate{}, err
		}
		return sqlPredicate{SQL: "NOT (" + inner.SQL + ")", Args: inner.Args}, nil
	}
	field, ok := s.Fields[f.Field]
	if !ok || !field.Filterable {
		return sqlPredicate{}, query.Invalid(path+".field", "field", "不支持查询字段："+f.Field)
	}
	if !slices.Contains(field.Operators, f.Op) {
		return sqlPredicate{}, query.Invalid(path+".op", "operator", "不支持的查询操作符："+f.Op)
	}
	col := `"` + s.Table + `"."` + field.Column + `"`
	switch f.Op {
	case "is_null":
		if len(bytes.TrimSpace(f.Value)) > 0 {
			return sqlPredicate{}, query.Invalid(path+".value", "shape", "空值操作符不接受 value")
		}
		return sqlPredicate{SQL: col + " IS NULL"}, nil
	case "is_not_null":
		if len(bytes.TrimSpace(f.Value)) > 0 {
			return sqlPredicate{}, query.Invalid(path+".value", "shape", "空值操作符不接受 value")
		}
		return sqlPredicate{SQL: col + " IS NOT NULL"}, nil
	case "is_empty":
		if len(bytes.TrimSpace(f.Value)) > 0 {
			return sqlPredicate{}, query.Invalid(path+".value", "shape", "空值操作符不接受 value")
		}
		return sqlPredicate{SQL: "(" + col + " IS NULL OR " + col + " = '')"}, nil
	case "is_not_empty":
		if len(bytes.TrimSpace(f.Value)) > 0 {
			return sqlPredicate{}, query.Invalid(path+".value", "shape", "空值操作符不接受 value")
		}
		return sqlPredicate{SQL: "(" + col + " IS NOT NULL AND " + col + " <> '')"}, nil
	case "between":
		return d.compileBetween(field, col, f.Value, path+".value")
	case "in", "not_in":
		return compileSet(field, col, f.Op, f.Value, path+".value")
	case "contains", "not_contains", "starts_with", "ends_with":
		val, err := parseFieldValue(field, f.Value, path+".value")
		if err != nil {
			return sqlPredicate{}, err
		}
		str, ok := val.(string)
		if !ok {
			return sqlPredicate{}, query.Invalid(path+".value", "type", "文本查询值必须为字符串")
		}
		escaped := escapeLike(str)
		pattern := "%" + escaped + "%"
		switch f.Op {
		case "starts_with":
			pattern = escaped + "%"
		case "ends_with":
			pattern = "%" + escaped
		}
		kw := "LIKE"
		if f.Op == "not_contains" {
			kw = "NOT LIKE"
		}
		if d == "postgres" {
			kw = strings.Replace(kw, "LIKE", "ILIKE", 1)
		}
		return sqlPredicate{SQL: col + " " + kw + ` ? ESCAPE '\'`, Args: []any{pattern}}, nil
	default:
		val, err := parseFieldValue(field, f.Value, path+".value")
		if err != nil {
			return sqlPredicate{}, err
		}
		opSQL := map[string]string{"eq": "=", "ne": "<>", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[f.Op]
		return d.comparePredicate(field, col, opSQL, val), nil
	}
}

func (d sqlDialect) comparePredicate(field catalogField, col, opSQL string, val any) sqlPredicate {
	if d != "postgres" && field.Type == "datetime" && !field.UTCStored {
		return sqlPredicate{SQL: "julianday(" + col + ") " + opSQL + " julianday(?)", Args: []any{val}}
	}
	return sqlPredicate{SQL: col + " " + opSQL + " ?", Args: []any{val}}
}

func (d sqlDialect) compileBetween(field catalogField, col string, raw json.RawMessage, path string) (sqlPredicate, error) {
	var bounds struct {
		Start        json.RawMessage `json:"start"`
		End          json.RawMessage `json:"end"`
		IncludeStart *bool           `json:"includeStart"`
		IncludeEnd   *bool           `json:"includeEnd"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&bounds); err != nil {
		return sqlPredicate{}, query.Invalid(path, "type", "范围查询值格式无效")
	}
	if len(bytes.TrimSpace(bounds.Start)) == 0 && len(bytes.TrimSpace(bounds.End)) == 0 {
		return sqlPredicate{}, query.Invalid(path, "range", "范围查询至少需要 start 或 end")
	}
	parts := []sqlPredicate{}
	var startVal, endVal any
	if len(bytes.TrimSpace(bounds.Start)) > 0 {
		v, err := parseFieldValue(field, bounds.Start, path+".start")
		if err != nil {
			return sqlPredicate{}, err
		}
		startVal = v
		op := ">"
		if bounds.IncludeStart == nil || *bounds.IncludeStart {
			op = ">="
		}
		parts = append(parts, d.comparePredicate(field, col, op, v))
	}
	if len(bytes.TrimSpace(bounds.End)) > 0 {
		v, err := parseFieldValue(field, bounds.End, path+".end")
		if err != nil {
			return sqlPredicate{}, err
		}
		endVal = v
		op := "<"
		if bounds.IncludeEnd == nil || *bounds.IncludeEnd {
			op = "<="
		}
		parts = append(parts, d.comparePredicate(field, col, op, v))
	}
	if startVal != nil && endVal != nil && compareParsed(startVal, endVal) > 0 {
		return sqlPredicate{}, query.Invalid(path, "range", "起始值不能大于结束值")
	}
	return joinSQL("AND", parts), nil
}

func compileSet(field catalogField, col, op string, raw json.RawMessage, path string) (sqlPredicate, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		return sqlPredicate{}, query.Invalid(path, "type", "集合查询值必须为数组")
	}
	if len(items) > 1000 {
		return sqlPredicate{}, query.Invalid(path, "budget", "集合查询最多 1000 项")
	}
	if len(items) == 0 {
		if op == "in" {
			return sqlPredicate{SQL: "1 = 0"}, nil
		}
		return sqlPredicate{SQL: "1 = 1"}, nil
	}
	args := make([]any, 0, len(items))
	placeholders := make([]string, 0, len(items))
	for i, item := range items {
		v, err := parseFieldValue(field, item, fmt.Sprintf("%s[%d]", path, i))
		if err != nil {
			return sqlPredicate{}, err
		}
		args = append(args, v)
		placeholders = append(placeholders, "?")
	}
	kw := "IN"
	if op == "not_in" {
		kw = "NOT IN"
	}
	return sqlPredicate{SQL: col + " " + kw + " (" + strings.Join(placeholders, ",") + ")", Args: args}, nil
}

func parseFieldValue(field catalogField, raw json.RawMessage, path string) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, query.Invalid(path, "type", "查询值不能为空")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, query.Invalid(path, "type", "查询值格式无效")
	}
	switch field.Type {
	case "string", "enum":
		s, ok := v.(string)
		if !ok {
			return nil, query.Invalid(path, "type", "查询值必须为字符串")
		}
		if len(s) > 4096 {
			return nil, query.Invalid(path, "budget", "文本查询值过长")
		}
		if len(field.Enum) > 0 && !slices.Contains(field.Enum, s) {
			return nil, query.Invalid(path, "enum", "查询值不在允许范围内")
		}
		return s, nil
	case "boolean":
		b, ok := v.(bool)
		if !ok {
			return nil, query.Invalid(path, "type", "查询值必须为布尔值")
		}
		return b, nil
	case "integer":
		num, ok := v.(json.Number)
		if !ok {
			return nil, query.Invalid(path, "type", "查询值必须为整数")
		}
		n, err := strconv.ParseInt(num.String(), 10, 64)
		if err != nil {
			return nil, query.Invalid(path, "type", "查询值必须为有效整数")
		}
		return n, nil
	case "unsigned":
		num, ok := v.(json.Number)
		if !ok {
			return nil, query.Invalid(path, "type", "查询值必须为非负整数")
		}
		n, err := strconv.ParseUint(num.String(), 10, 64)
		if err != nil {
			return nil, query.Invalid(path, "type", "查询值必须为有效非负整数")
		}
		return n, nil
	case "number":
		num, ok := v.(json.Number)
		if !ok {
			return nil, query.Invalid(path, "type", "查询值必须为数字")
		}
		n, err := num.Float64()
		if err != nil {
			return nil, query.Invalid(path, "type", "查询值必须为有效数字")
		}
		return n, nil
	case "datetime":
		s, ok := v.(string)
		if !ok {
			return nil, query.Invalid(path, "type", "时间查询值必须为带时区的 ISO 时间字符串")
		}
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return nil, query.Invalid(path, "type", "时间格式无效，请使用带时区的 ISO 时间")
		}
		return t.UTC(), nil
	default:
		return nil, query.Invalid(path, "type", "不支持查询该字段类型")
	}
}

func compareParsed(a, b any) int {
	switch av := a.(type) {
	case time.Time:
		bv := b.(time.Time)
		return av.Compare(bv)
	case int64:
		bv := b.(int64)
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
		return 0
	case uint64:
		bv := b.(uint64)
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
		return 0
	case float64:
		bv := b.(float64)
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
		return 0
	default:
		return 0
	}
}

func joinSQL(op string, parts []sqlPredicate) sqlPredicate {
	if len(parts) == 0 {
		return sqlPredicate{SQL: "1 = 1"}
	}
	if len(parts) == 1 {
		return parts[0]
	}
	sqls := make([]string, 0, len(parts))
	var args []any
	for _, p := range parts {
		sqls = append(sqls, "("+p.SQL+")")
		args = append(args, p.Args...)
	}
	return sqlPredicate{SQL: "(" + strings.Join(sqls, " "+op+" ") + ")", Args: args}
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	return strings.ReplaceAll(s, `_`, `\_`)
}

func (d sqlDialect) prepareCatalogQuery(s *catalogSchema, req query.Request) (sqlPredicate, string, query.Page, error) {
	if err := req.Validate(); err != nil {
		return sqlPredicate{}, "", query.Page{}, err
	}
	if len(req.Expand) > 0 {
		return sqlPredicate{}, "", query.Page{}, query.Invalid("expand", "unsupported", "当前资源不支持关联展开")
	}
	if req.ViewID != 0 {
		return sqlPredicate{}, "", query.Page{}, query.Invalid("viewId", "unsupported", "当前资源不支持服务端视图")
	}
	for i, key := range req.Fields {
		if f, ok := s.Fields[key]; !ok || !f.Readable {
			return sqlPredicate{}, "", query.Page{}, query.Invalid(fmt.Sprintf("fields[%d]", i), "field", "不支持返回字段："+key)
		}
	}
	page, err := req.Page.Normalize()
	if err != nil {
		return sqlPredicate{}, "", query.Page{}, err
	}
	if page.Mode == "cursor" {
		return sqlPredicate{}, "", query.Page{}, query.Invalid("page.mode", "cursor_disabled", "当前仅支持页码分页")
	}
	where, err := d.compileCatalogFilter(s, req.Filter, "filter")
	if err != nil {
		return sqlPredicate{}, "", query.Page{}, err
	}
	seenSort := map[string]bool{}
	orderParts := make([]string, 0, len(req.Sort)+1)
	for i, item := range req.Sort {
		if seenSort[item.Field] {
			return sqlPredicate{}, "", query.Page{}, query.Invalid(fmt.Sprintf("sort[%d]", i), "sort", "排序字段重复："+item.Field)
		}
		seenSort[item.Field] = true
		f, ok := s.Fields[item.Field]
		if !ok || !f.Sortable {
			return sqlPredicate{}, "", query.Page{}, query.Invalid(fmt.Sprintf("sort[%d].field", i), "sort", "不支持排序字段："+item.Field)
		}
		col := `"` + s.Table + `"."` + f.Column + `"`
		dir := strings.ToUpper(item.Direction)
		orderParts = append(orderParts, "("+col+" IS NULL) ASC", col+" "+dir)
	}
	if len(req.Sort) == 0 {
		orderParts = append(orderParts, `"`+s.Table+`"."id" DESC`)
	} else {
		orderParts = append(orderParts, `"`+s.Table+`"."id" ASC`)
	}
	return where, strings.Join(orderParts, ", "), page, nil
}

func catalogQuery[T schema.Tabler](
	ctx context.Context,
	db *gorm.DB,
	s *catalogSchema,
	req query.Request,
	source func(*gorm.DB) *gorm.DB,
) (*CatalogResult[T], error) {
	where, orderSQL, page, err := dialect(db).prepareCatalogQuery(s, req)
	if err != nil {
		return nil, err
	}
	result := &CatalogResult[T]{
		Items: []T{},
		PageInfo: query.PageInfo{
			Number: page.Number,
			Size:   page.Size,
		},
	}
	err = readSnapshot(db.WithContext(ctx), func(tx *gorm.DB) error {
		makeBase := func() *gorm.DB {
			return tx.Table("(?) AS "+s.Table, source(tx)).Where(where.SQL, where.Args...)
		}
		if req.IncludeTotal {
			var total int64
			if e := makeBase().Count(&total).Error; e != nil {
				return e
			}
			result.Total = &total
		}
		var rows []T
		offset := (page.Number - 1) * page.Size
		if e := makeBase().Order(orderSQL).Limit(page.Size + 1).Offset(offset).Find(&rows).Error; e != nil {
			return e
		}
		if len(rows) > page.Size {
			result.PageInfo.HasMore = true
			rows = rows[:page.Size]
		}
		if rows == nil {
			rows = []T{}
		}
		result.Items = rows
		return nil
	})
	return result, err
}

func catalogExport[T schema.Tabler](
	ctx context.Context,
	db *gorm.DB,
	s *catalogSchema,
	req query.Request,
	source func(*gorm.DB) *gorm.DB,
	enrich func([]T) error,
	emit func(T) error,
) (int64, error) {
	req.Page = query.Page{Mode: "offset", Number: 1, Size: 500}
	where, orderSQL, _, err := dialect(db).prepareCatalogQuery(s, req)
	if err != nil {
		return 0, err
	}
	const chunkSize = 500
	const maxExportRows = 50000
	var count int64
	for offset := 0; offset < maxExportRows; offset += chunkSize {
		var rows []T
		if err := db.WithContext(ctx).
			Table("(?) AS "+s.Table, source(db.WithContext(ctx))).
			Where(where.SQL, where.Args...).
			Order(orderSQL).
			Limit(chunkSize).
			Offset(offset).
			Find(&rows).Error; err != nil {
			return count, err
		}
		if len(rows) == 0 {
			break
		}
		if enrich != nil {
			if err := enrich(rows); err != nil {
				return count, err
			}
		}
		for i := range rows {
			if err := emit(rows[i]); err != nil {
				return count, err
			}
			count++
		}
		if len(rows) < chunkSize {
			break
		}
	}
	return count, nil
}

func (r *Gateway) serverSource(tx *gorm.DB) *gorm.DB {
	fields, args := r.healthSummarySQL(time.Now().UTC())
	return tx.Table("mcp_servers s").Joins("LEFT JOIN mcp_server_health_states hs ON hs.server_id=s.id").Joins("LEFT JOIN mcp_search_entries se ON se.scope = 'server:' || CAST(s.id AS TEXT)").Select(`'/mcp/' || COALESCE(NULLIF(s.mcp_alias,''),s.namespace) AS mcp_path, COALESCE(se.mode,'direct') AS tool_mode, COALESCE(se.version,0) AS tool_mode_version,s.publish_mode,s.published_catalog_id,s.latest_catalog_id,s.pending_catalog_id,s.protection,s.health_check_enabled,s.health_check_method,s.auth_type,COALESCE(NULLIF(s.transport_type,''),'streamable_http') AS transport_type,`+fields+`,s.id,s.created_at,s.updated_at,s.deleted_at,s.version,s.name,s.namespace,s.url,s.description,s.enabled,s.status,s.protocol_version,s.last_error,s.last_synced_at,
   (SELECT COUNT(*) FROM mcp_tools t WHERE t.server_id=s.id AND t.deleted_at IS NULL) AS tool_count,
   CASE WHEN s.headers IS NOT NULL AND s.headers NOT IN ('','{}','null') THEN TRUE ELSE FALSE END AS has_headers`, args...).Where("s.deleted_at IS NULL")
}

func (r *Gateway) toolSource(tx *gorm.DB) *gorm.DB {
	return tx.Table("mcp_tools t").Joins("JOIN mcp_servers s ON s.id=t.server_id AND s.deleted_at IS NULL").Select(`t.id,t.created_at,t.updated_at,t.deleted_at,t.version,t.server_id,s.name AS server_name,t.name,t.gateway_name,CASE WHEN ` + dialect(tx).validDefinition() + ` THEN t.definition ELSE '{}' END AS definition,t.enabled,
   ` + dialect(tx).descriptionSQL() + ` AS description,
   CASE WHEN s.enabled AND t.enabled THEN TRUE ELSE FALSE END AS available`).Where("t.deleted_at IS NULL")
}

func (r *Gateway) ServerQuery(ctx context.Context, req query.Request) (*CatalogResult[model.ServerRow], error) {
	return catalogQuery[model.ServerRow](ctx, r.DB, serverSchema, req, r.serverSource)
}

func (r *Gateway) ServerExport(ctx context.Context, req query.Request, emit func(model.ServerRow) error) (int64, error) {
	return catalogExport[model.ServerRow](ctx, r.DB, serverSchema, req, r.serverSource, nil, emit)
}

func (r *Gateway) ToolQuery(ctx context.Context, req query.Request) (*CatalogResult[model.ToolRow], error) {
	return catalogQuery[model.ToolRow](ctx, r.DB, toolSchema, req, r.toolSource)
}

func (r *Gateway) ToolExport(ctx context.Context, req query.Request, emit func(model.ToolRow) error) (int64, error) {
	return catalogExport[model.ToolRow](ctx, r.DB, toolSchema, req, r.toolSource, nil, emit)
}
