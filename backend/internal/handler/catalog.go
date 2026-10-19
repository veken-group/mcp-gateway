package handler

import (
	"context"
	"net/http"
	"strings"

	"github.com/ronannnn/infra/model/request/query"
	"github.com/ronannnn/infra/model/response"
	"github.com/veken/veken-mcp-gateway/internal/repo"
)

// All read-only catalogs share request validation and list/count response shapes.
func serveCatalog[T any](h *Gateway, w http.ResponseWriter, r *http.Request, load func(context.Context, query.Query, repo.CatalogMode) (*response.PageResult[T], error)) {
	var q query.Query
	if !decode(w, r, &q) {
		return
	}
	mode := repo.CatalogCountList
	switch {
	case strings.HasSuffix(r.URL.Path, "/list"):
		mode = repo.CatalogList
	case strings.HasSuffix(r.URL.Path, "/count"):
		mode = repo.CatalogCount
	}
	page, err := load(r.Context(), q, mode)
	if err != nil {
		h.fail(w, err)
		return
	}
	if mode == repo.CatalogCount {
		Write(w, http.StatusOK, map[string]any{"data": page.Total})
		return
	}
	Write(w, http.StatusOK, map[string]any{"data": page})
}
