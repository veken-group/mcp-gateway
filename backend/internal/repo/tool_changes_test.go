package repo

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/ronannnn/infra/data/query"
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
		orders []query.Sort
		want   []uint
	}{
		{"default", nil, []uint{3, 2, 1}},
		{"id descending", []query.Sort{{Field: "id", Direction: "desc"}}, []uint{3, 2, 1}},
		{"time descending with id tie breaker", []query.Sort{{Field: "detectedAt", Direction: "desc"}}, []uint{1, 3, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i, want := range tc.want {
				page, err := r.ToolChangeQuery(context.Background(), query.Request{Page: query.Page{Mode: "offset", Number: i + 1, Size: 1}, Sort: tc.orders, IncludeTotal: true})
				if err != nil {
					t.Fatal(err)
				}
				if page.Total == nil || *page.Total != 3 || len(page.Items) != 1 || page.Items[0].Id != want {
					t.Fatalf("page %d = %+v, want id %d", i+1, page, want)
				}
			}
		})
	}
	page, err := r.ToolChangeQuery(context.Background(), query.Request{
		Filter: &query.Filter{And: []query.Filter{
			{Field: "serverId", Op: "eq", Value: json.RawMessage(`1`)},
			{Field: "id", Op: "lt", Value: json.RawMessage(`2`)},
		}},
		Page:         query.Page{Mode: "offset", Number: 1, Size: 10},
		IncludeTotal: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total == nil || *page.Total != 1 || len(page.Items) != 1 || page.Items[0].Id != 1 {
		t.Fatalf("cursor scope = %+v", page)
	}
}
