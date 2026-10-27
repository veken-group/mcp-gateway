package repo

import (
	"context"
	"testing"
	"time"

	"github.com/ronannnn/infra/model/request/query"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func TestToolChangeSortingAndCursorPagination(t *testing.T) {
	db := analyticsDB(t)
	r := &Gateway{DB: db}
	at := time.Now().UTC()
	for i, offset := range []time.Duration{time.Hour, 0, time.Hour} {
		row := model.ToolCatalogRevision{ServerId: 1, DetectedAt: at.Add(offset), Status: "pending"}
		if i == 2 {
			row.ServerId = 2
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name   string
		orders []query.OrderQueryItem
		want   []uint
	}{
		{"default", nil, []uint{3, 2, 1}},
		{"id descending", []query.OrderQueryItem{{Field: "id", Order: "desc"}}, []uint{3, 2, 1}},
		{"time descending with id tie breaker", []query.OrderQueryItem{{Field: "detectedAt", Order: "desc"}}, []uint{1, 3, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i, want := range tc.want {
				page, err := r.ToolChangePage(context.Background(), query.Query{Pagination: query.Pagination{PageNum: i + 1, PageSize: 1}, OrderQuery: tc.orders}, CatalogCountList)
				if err != nil {
					t.Fatal(err)
				}
				if page.Total != 3 || len(page.List) != 1 || page.List[0].Id != want {
					t.Fatalf("page %d = %+v, want id %d", i+1, page, want)
				}
			}
		})
	}
	page, err := r.ToolChangePage(context.Background(), query.Query{WhereQuery: query.WhereQuery{Items: []query.WhereQueryItem{{Field: "serverId", Opr: "eq", Value: 1}, {Field: "id", Opr: "lt", Value: 2}}}, Pagination: query.Pagination{PageNum: 1, PageSize: 10}}, CatalogCountList)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.List) != 1 || page.List[0].Id != 1 {
		t.Fatalf("cursor scope = %+v", page)
	}
}
