package repo

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/ronannnn/infra/model/request/query"
	"github.com/ronannnn/infra/model/response"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

type QueryError struct{ Message string }

func (e QueryError) Error() string { return e.Message }

// Validate before calling infra's query builder: its string operators expect
// strings, and private storage columns must never be queryable via the catalog.
func validateQuery(q query.Query, columns map[string]string) error {
	if q.Pagination.PageNum < 0 || q.Pagination.PageSize < 0 || q.Pagination.PageSize > 500 || q.Pagination.PageNum > 1000000 {
		return QueryError{"分页参数无效，每页最多 500 条；导出可使用 pageSize=0"}
	}
	if len(q.SelectQuery) > 0 || len(q.OrQuery) > 0 {
		return QueryError{"请通过 whereQuery 条件组查询，不支持自定义返回字段"}
	}
	total := 0
	var group func([]query.WhereQueryItem, []query.WhereQueryItemGroup, int) error
	group = func(items []query.WhereQueryItem, groups []query.WhereQueryItemGroup, depth int) error {
		if depth > 8 {
			return QueryError{"查询条件组嵌套过深"}
		}
		total += len(items) + len(groups)
		if total > 100 {
			return QueryError{"查询条件最多 100 项"}
		}
		for _, i := range items {
			if _, ok := columns[i.Field]; !ok || i.Custom {
				return QueryError{"不支持查询字段：" + i.Field}
			}
			if i.AndOr != "" && i.AndOr != "and" && i.AndOr != "or" {
				return QueryError{"查询连接符必须为 and 或 or"}
			}
			switch i.Opr {
			case "like", "not_like", "start_like", "end_like", "text_arr_str_like":
				if i.Value != nil {
					if _, ok := i.Value.(string); !ok {
						return QueryError{"文本查询值必须为字符串"}
					}
				}
				if i.Opr == "text_arr_str_like" {
					return QueryError{"不支持数组查询"}
				}
			case "eq", "ne", "gt", "gte", "lt", "lte", "is", "is_not", "str_len_eq", "str_len_ne", "str_len_gt", "str_len_gte", "str_len_lt", "str_len_lte":
				if !scalar(i.Value) {
					return QueryError{"查询值必须为字符串、数字或布尔值"}
				}
			case "in", "not_in":
				if i.Value != nil {
					v := reflect.ValueOf(i.Value)
					if v.Kind() != reflect.Slice || v.Len() > 1000 {
						return QueryError{"集合查询值必须为数组，最多 1000 项"}
					}
					for n := 0; n < v.Len(); n++ {
						if !scalar(v.Index(n).Interface()) {
							return QueryError{"集合查询仅支持简单值"}
						}
					}
				}
			case "range_gt_lt", "range_gt_lte", "range_gte_lt", "range_gte_lte":
				if i.Value != nil {
					r, ok := query.ParseRange(i.Value)
					if !ok || !scalar(r.Start) || !scalar(r.End) {
						return QueryError{"范围查询值无效"}
					}
				}
			case "is_null", "is_not_null", "is_empty", "is_not_empty":
			default:
				return QueryError{"不支持的查询操作符：" + i.Opr}
			}
		}
		for _, g := range groups {
			if g.AndOr != "" && g.AndOr != "and" && g.AndOr != "or" {
				return QueryError{"查询连接符必须为 and 或 or"}
			}
			if err := group(g.Items, g.Groups, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := group(q.WhereQuery.Items, q.WhereQuery.Groups, 0); err != nil {
		return err
	}
	for _, o := range q.OrderQuery {
		if _, ok := columns[o.Field]; !ok || o.Custom {
			return QueryError{"不支持排序字段：" + o.Field}
		}
		switch strings.ToLower(o.Order) {
		case "asc", "desc", "str_len_asc", "str_len_desc":
		default:
			return QueryError{"排序方向无效"}
		}
	}
	return nil
}
func scalar(v any) bool {
	switch v.(type) {
	case nil, string, bool, float64, float32, int, int64, uint:
		return true
	}
	return false
}

type CatalogMode string

const (
	CatalogList      CatalogMode = "list"
	CatalogCount     CatalogMode = "count"
	CatalogCountList CatalogMode = "countlist"
)

func catalogPage[T schema.Tabler](ctx context.Context, db *gorm.DB, q query.Query, mode CatalogMode, source func(*gorm.DB) *gorm.DB, omitJSONTags ...string) (*response.PageResult[T], error) {
	var row T
	columns := query.CamelToSnakeFromStruct(row)
	delete(columns, "definition")
	delete(columns, "deletedAt")
	for _, tag := range omitJSONTags {
		delete(columns, tag)
	}
	if err := validateQuery(q, columns); err != nil {
		return nil, err
	}
	filter := query.ConditionFilter{EnableWhere: true, EnableOrder: true}
	conditions, err := catalogConditions(q, row, filter)
	if err != nil {
		return nil, QueryError{err.Error()}
	}
	pagination := q.Pagination
	if pagination.PageSize > 0 && pagination.PageNum == 0 {
		pagination.PageNum = 1
	}
	result := &response.PageResult[T]{List: []*T{}, PageNum: pagination.PageNum, PageSize: pagination.PageSize}
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		makeBase := func() *gorm.DB { return tx.Table("(?) AS "+row.TableName(), source(tx)).Scopes(conditions) }
		if mode != CatalogList {
			if e := makeBase().Count(&result.Total).Error; e != nil {
				return e
			}
		}
		if mode == CatalogCount {
			return nil
		}
		list := makeBase()
		// Apply tie-breakers after the deferred query scope, so user sorting wins.
		list = list.Scopes(func(ordered *gorm.DB) *gorm.DB {
			if len(q.OrderQuery) == 0 {
				return ordered.Order(fmt.Sprintf("%s.id DESC", row.TableName()))
			}
			return ordered.Order(row.TableName() + ".id ASC")
		})
		return list.Scopes(query.Paginate(pagination)).Find(&result.List).Error
	})
	return result, err
}
func (r *Gateway) ServerPage(ctx context.Context, q query.Query, mode CatalogMode) (*response.PageResult[model.ServerRow], error) {
	return catalogPage[model.ServerRow](ctx, r.DB, q, mode, func(tx *gorm.DB) *gorm.DB {
		fields, args := r.healthSummarySQL(time.Now().UTC())
		return tx.Table("mcp_servers s").Joins("LEFT JOIN mcp_server_health_states hs ON hs.server_id=s.id").Joins("LEFT JOIN mcp_search_entries se ON se.scope = 'server:' || s.id").Select(`'/mcp/' || COALESCE(NULLIF(s.mcp_alias,''),s.namespace) AS mcp_path, COALESCE(se.mode,'direct') AS tool_mode, COALESCE(se.version,0) AS tool_mode_version,s.publish_mode,s.published_catalog_id,s.latest_catalog_id,s.pending_catalog_id,s.protection,s.health_check_enabled,s.health_check_method,`+fields+`,s.id,s.created_at,s.updated_at,s.deleted_at,s.version,s.name,s.namespace,s.url,s.description,s.enabled,s.status,s.protocol_version,s.last_error,s.last_synced_at,
   (SELECT COUNT(*) FROM mcp_tools t WHERE t.server_id=s.id AND t.deleted_at IS NULL) AS tool_count,
   CASE WHEN s.headers IS NOT NULL AND s.headers NOT IN ('','{}','null') THEN 1 ELSE 0 END AS has_headers`, args...).Where("s.deleted_at IS NULL")
	})
}
func (r *Gateway) ToolPage(ctx context.Context, q query.Query, mode CatalogMode) (*response.PageResult[model.ToolRow], error) {
	return catalogPage[model.ToolRow](ctx, r.DB, q, mode, func(tx *gorm.DB) *gorm.DB {
		return tx.Table("mcp_tools t").Joins("JOIN mcp_servers s ON s.id=t.server_id AND s.deleted_at IS NULL").Select(`t.id,t.created_at,t.updated_at,t.deleted_at,t.version,t.server_id,s.name AS server_name,t.name,t.gateway_name,t.definition,t.enabled,
   COALESCE(json_extract(t.definition,'$.description'),'') AS description,
   CASE WHEN s.enabled AND t.enabled THEN 1 ELSE 0 END AS available`).Where("t.deleted_at IS NULL")
	})
}
