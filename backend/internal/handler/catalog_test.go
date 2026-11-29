package handler_test

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestCatalogProtocolEndpoints(t *testing.T) {
	_, gateway, _, _ := newVirtualFixture(t)

	// 1. Query metadata & permissions
	for _, resource := range []string{"mcp-servers", "mcp-tools", "virtual-mcps", "tool-changes", "tool-call-records", "sync-records", "health-events"} {
		resp, err := http.Get(gateway.URL + "/api/v1/permissions/" + resource)
		if err != nil {
			t.Fatal(err)
		}
		var perm struct {
			Success bool `json:"success"`
			Data    struct {
				Resource string          `json:"resource"`
				Actions  map[string]bool `json:"actions"`
			} `json:"data"`
		}
		decodeJSON(t, resp, &perm)
		if !perm.Success || perm.Data.Resource != resource || !perm.Data.Actions["view"] {
			t.Fatalf("permissions(%s) = %+v", resource, perm)
		}
	}

	for _, endpoint := range []string{
		"/api/v1/servers/query-metadata",
		"/api/v1/tools/query-metadata",
		"/api/v1/virtual-mcps/query-metadata",
		"/api/v1/tool-changes/query-metadata",
		"/api/v1/tool-call-records/query-metadata",
		"/api/v1/sync-records/query-metadata",
		"/api/v1/health-events/query-metadata",
	} {
		resp, err := http.Get(gateway.URL + endpoint)
		if err != nil {
			t.Fatal(err)
		}
		var meta struct {
			Success bool `json:"success"`
			Data    struct {
				Fields          []any    `json:"fields"`
				PaginationModes []string `json:"paginationModes"`
				MaxPageSize     int      `json:"maxPageSize"`
			} `json:"data"`
		}
		decodeJSON(t, resp, &meta)
		if !meta.Success || len(meta.Data.Fields) == 0 || meta.Data.MaxPageSize != 500 || len(meta.Data.PaginationModes) != 1 || meta.Data.PaginationModes[0] != "offset" {
			t.Fatalf("metadata(%s) = %+v", endpoint, meta)
		}
	}

	// 2. Query AST filter & pagination
	resp := postJSON(t, gateway.URL+"/api/v1/servers/query", map[string]any{
		"filter": map[string]any{
			"and": []any{
				map[string]any{"field": "namespace", "op": "contains", "value": "fake"},
				map[string]any{"field": "enabled", "op": "eq", "value": true},
			},
		},
		"sort":         []any{map[string]any{"field": "id", "direction": "asc"}},
		"page":         map[string]any{"mode": "offset", "number": 1, "size": 1},
		"includeTotal": true,
	})
	var queryOut struct {
		Success bool `json:"success"`
		Data    struct {
			Items    []map[string]any `json:"items"`
			PageInfo struct {
				HasMore bool `json:"hasMore"`
				Number  int  `json:"number"`
				Size    int  `json:"size"`
			} `json:"pageInfo"`
			Total *int64 `json:"total"`
		} `json:"data"`
	}
	decodeJSON(t, resp, &queryOut)
	if !queryOut.Success || queryOut.Data.Total == nil || *queryOut.Data.Total < 1 || len(queryOut.Data.Items) != 1 {
		t.Fatalf("servers query = %+v", queryOut)
	}

	// 3. NDJSON export/all
	expResp := postJSON(t, gateway.URL+"/api/v1/servers/export/all", map[string]any{})
	defer expResp.Body.Close()
	if expResp.StatusCode != http.StatusOK || !strings.Contains(expResp.Header.Get("Content-Type"), "application/x-ndjson") {
		raw, _ := io.ReadAll(expResp.Body)
		t.Fatalf("export status=%d ct=%s body=%s", expResp.StatusCode, expResp.Header.Get("Content-Type"), raw)
	}
	scanner := bufio.NewScanner(expResp.Body)
	itemCount := 0
	var completed bool
	var completeCount int
	for scanner.Scan() {
		var ev struct {
			Type  string `json:"type"`
			Count int    `json:"count"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &ev); err != nil {
			t.Fatal(err)
		}
		switch ev.Type {
		case "item":
			itemCount++
		case "complete":
			completed = true
			completeCount = ev.Count
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if !completed || itemCount == 0 || completeCount != itemCount {
		t.Fatalf("export stream completed=%v itemCount=%d completeCount=%d", completed, itemCount, completeCount)
	}

	// 4. FailureEnvelope on invalid query field or cursor mode
	badResp := postJSON(t, gateway.URL+"/api/v1/servers/query", map[string]any{
		"filter": map[string]any{"field": "headers", "op": "eq", "value": "secret"},
	})
	defer badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", badResp.StatusCode)
	}
	var failure struct {
		Success   bool   `json:"success"`
		RequestID string `json:"requestId"`
		Error     struct {
			Kind    string `json:"kind"`
			Reason  string `json:"reason"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(badResp.Body).Decode(&failure); err != nil {
		t.Fatal(err)
	}
	if failure.Success || failure.Error.Kind != "invalid_argument" || failure.Error.Reason == "" || failure.Error.Message == "" {
		t.Fatalf("failure envelope = %+v", failure)
	}
}
