package repo

import (
	"reflect"
	"strings"
	"time"

	"github.com/ronannnn/infra/model/request/query"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// SQLite stores timestamps as text. A raw RFC3339 query string sorts differently
// from GORM's space-separated values, even when the dates represent the same instant.
func catalogConditions(q query.Query, row schema.Tabler, filter query.ConditionFilter) (func(*gorm.DB) *gorm.DB, error) {
	fields := map[string]bool{}
	var inspect func(reflect.Type)
	inspect = func(t reflect.Type) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			ft := f.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if f.Anonymous {
				inspect(ft)
				continue
			}
			if ft == reflect.TypeOf(time.Time{}) {
				name := strings.Split(f.Tag.Get("json"), ",")[0]
				if name != "" && name != "-" {
					fields[name] = true
				}
			}
		}
	}
	inspect(reflect.TypeOf(row))
	parse := func(v any) (any, error) {
		if v == nil {
			return nil, nil
		}
		s, ok := v.(string)
		if !ok {
			return nil, QueryError{"时间查询值必须为带时区的 ISO 时间字符串"}
		}
		t, e := time.Parse(time.RFC3339Nano, s)
		if e != nil {
			return nil, QueryError{"时间格式无效，请使用带时区的 ISO 时间"}
		}
		return t.UTC(), nil
	}
	var normalize func([]query.WhereQueryItem, []query.WhereQueryItemGroup) error
	normalize = func(items []query.WhereQueryItem, groups []query.WhereQueryItemGroup) error {
		for i := range items {
			item := &items[i]
			if !fields[item.Field] {
				continue
			}
			var err error
			if strings.HasPrefix(item.Opr, "range_") {
				if r, ok := query.ParseRange(item.Value); ok {
					r.Start, err = parse(r.Start)
					if err != nil {
						return err
					}
					r.End, err = parse(r.End)
					item.Value = r
				}
			} else {
				switch item.Opr {
				case "eq", "ne", "gt", "gte", "lt", "lte", "is", "is_not":
					item.Value, err = parse(item.Value)
				case "is_null", "is_not_null", "is_empty", "is_not_empty":
				default:
					return QueryError{"时间字段仅支持比较、范围与空值查询"}
				}
			}
			if err != nil {
				return err
			}
		}
		for i := range groups {
			if e := normalize(groups[i].Items, groups[i].Groups); e != nil {
				return e
			}
		}
		return nil
	}
	if e := normalize(q.WhereQuery.Items, q.WhereQuery.Groups); e != nil {
		return nil, e
	}
	condition := &query.DbConditionImpl{}
	if e := query.ResolveQuery(q, row, condition, filter); e != nil {
		return nil, e
	}
	var wrap func(*query.DbConditionWhereGroup)
	wrap = func(group *query.DbConditionWhereGroup) {
		for i := range group.Items {
			item := &group.Items[i]
			if _, ok := item.Value.(time.Time); ok {
				parts := strings.SplitN(item.Key, " ", 2)
				// Observation timestamps are written in UTC; typed UTC bounds retain
				// nanosecond ordering and permit the existing datetime indexes.
				utcColumn := false
				for _, column := range []string{"started_at", "finished_at", "occurred_at", "last_synced_at", "last_health_checked_at"} {
					if strings.HasSuffix(parts[0], `."`+column+`"`) {
						utcColumn = true
						break
					}
				}
				if utcColumn {
					continue
				}
				item.Key = "julianday(" + parts[0] + ") " + strings.Replace(parts[1], "?", "julianday(?)", 1)
			}
		}
		for i := range group.Groups {
			wrap(&group.Groups[i])
		}
	}
	for i := range condition.Where {
		wrap(&condition.Where[i])
	}
	return query.MakeCondition(condition), nil
}
