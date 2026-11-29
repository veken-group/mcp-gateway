package handler_test

import (
	"encoding/json"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestNotificationSettingsAndRecordsHTTP(t *testing.T) {
	svc, server, _, _ := newVirtualFixture(t)
	seed := model.NotificationSetting{Scope: "global", Version: 1, Policy: model.DefaultNotificationPolicy(false, nil)}
	if err := svc.Repo.DB.Create(&seed).Error; err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+"/api/v1"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, _ := io.ReadAll(response.Body)
		return response.StatusCode, raw
	}
	code, raw := request("GET", "/notifications/settings", "")
	var view struct {
		Data model.NotificationSettingsView `json:"data"`
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	if code != 200 || view.Data.Version != 1 || *view.Data.Effective.QueueSeconds != 60 || strings.Contains(string(raw), "password") {
		t.Fatalf("get settings: %d %s", code, raw)
	}
	code, raw = request("PUT", "/notifications/settings", `{"version":1,"policy":{"enabled":true,"recipients":["ops@example.com"],"queueSeconds":120}}`)
	if code != 200 {
		t.Fatalf("save settings: %d %s", code, raw)
	}
	code, _ = request("PUT", "/notifications/settings", `{"version":1,"policy":{}}`)
	if code != 409 {
		t.Fatalf("stale config: %d", code)
	}
	code, _ = request("GET", "/notifications/settings?scope=server:999", "")
	if code != 404 {
		t.Fatalf("invalid scope: %d", code)
	}
	code, _ = request("PUT", "/notifications/settings", `{"version":2,"policy":{"queueSeconds":0}}`)
	if code != 400 {
		t.Fatalf("invalid settings: %d", code)
	}
	for _, path := range []string{"/notifications/records", "/notifications/alerts"} {
		code, raw = request("POST", path, `{"page":1,"pageSize":20}`)
		if code != 200 || !strings.Contains(string(raw), `"items":[]`) {
			t.Fatalf("record page: %d %s", code, raw)
		}
	}
	code, _ = request("POST", "/notifications/records", `{"pageSize":101}`)
	if code != 400 {
		t.Fatalf("page bound: %d", code)
	}
}

func TestNotificationNativeTableQueries(t *testing.T) {
	svc, server, _, _ := newVirtualFixture(t)
	for _, row := range []model.Notification{{Name: "订单服务", Scope: "server:1", Status: "sent", Kind: "toolChange", DedupeKey: "first"}, {Name: "知识库", Scope: "server:2", Status: "failed", Kind: "sync", DedupeKey: "second"}} {
		if err := svc.Repo.DB.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	state := model.AlertState{Key: "server:1:sync", Scope: "server:1", Name: "订单服务", Kind: "sync", Status: "active"}
	if err := svc.Repo.DB.Create(&state).Error; err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"records", "alerts"} {
		body := `{"filter":{"field":"scope","op":"eq","value":"server:1"},"sort":[{"field":"name","direction":"asc"}],"page":{"mode":"offset","number":1,"size":20},"includeTotal":true}`
		response, err := http.Post(server.URL+"/api/v1/notifications/"+path+"/query", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != 200 || !strings.Contains(string(raw), `"total":1`) || !strings.Contains(string(raw), "订单服务") || strings.Contains(string(raw), "知识库") {
			t.Fatalf("native %s query: %d %s", path, response.StatusCode, raw)
		}
	}
}
