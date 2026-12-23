package handler_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	infradb "github.com/veken/veken-mcp-gateway/internal/base/infra/db"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/handler"
	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"github.com/veken/veken-mcp-gateway/internal/router"
	"github.com/veken/veken-mcp-gateway/internal/service"
	"go.uber.org/zap"
)

func newExtensionGateway(t *testing.T, servers []model.Server, tools []model.Tool) (*service.Gateway, *httptest.Server) {
	t.Helper()
	db, closeDB, err := infradb.ProvideService(&infra.DbCfg{Path: filepath.Join(t.TempDir(), "ext.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDB)

	for i := range servers {
		if err := db.Create(&servers[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := range tools {
		if tools[i].ServerId == 0 && len(servers) > 0 {
			tools[i].ServerId = servers[0].Id
		}
		if err := db.Create(&tools[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	logger := zap.NewNop().Sugar()
	cfg := &infra.Cfg{
		ToolCallRecords: infra.ToolCallRecordsCfg{Enabled: true, MaxContentBytes: 16384},
		ToolCallLog:     infra.ToolCallLogCfg{StdoutEnabled: false},
		Auth:            infra.AuthCfg{Enabled: false},
	}
	calls, closeCalls, err := observation.New(cfg, db, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeCalls)
	r := repo.NewGateway(db, &infra.HealthCheckCfg{Enabled: false, RecoveryThreshold: 1, Timeout: 5 * time.Second})
	health := service.NewHealth(r, r.HealthCfg, &infra.ToolSyncCfg{Interval: time.Hour}, logger, calls)
	svc, err := service.NewConfiguredGateway(r, health, calls, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	h := handler.NewGateway(svc, logger)
	mux := router.NewApiV1Router(h, &infra.WebCfg{}, calls).RegisterRoutes()
	gw := httptest.NewServer(mux)
	t.Cleanup(gw.Close)
	return svc, gw
}

func TestResourcesPromptsCompletionsAndSubscribe(t *testing.T) {
	var upstreamServer *mcp.Server
	upstreamServer = mcp.NewServer(&mcp.Implementation{Name: "ext-up", Version: "1.0.0"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{
			Tools:       &mcp.ToolCapabilities{},
			Resources:   &mcp.ResourceCapabilities{Subscribe: true},
			Prompts:     &mcp.PromptCapabilities{},
			Completions: &mcp.CompletionCapabilities{},
		},
		CompletionHandler: func(_ context.Context, req *mcp.CompleteRequest) (*mcp.CompleteResult, error) {
			return &mcp.CompleteResult{
				Completion: mcp.CompletionResultDetails{Values: []string{"item-" + req.Params.Argument.Value}},
			}, nil
		},
		SubscribeHandler: func(_ context.Context, _ *mcp.SubscribeRequest) error {
			return nil
		},
		UnsubscribeHandler: func(_ context.Context, _ *mcp.UnsubscribeRequest) error {
			return nil
		},
	})
	upstreamServer.AddResource(&mcp.Resource{URI: "file:///readme.md", Name: "readme", MIMEType: "text/markdown"}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "text/markdown", Text: "# Hello"}}}, nil
	})
	upstreamServer.AddResourceTemplate(&mcp.ResourceTemplate{URITemplate: "docs://{slug}", Name: "docs"}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, Text: "doc body"}}}, nil
	})
	upstreamServer.AddPrompt(&mcp.Prompt{Name: "summarize", Arguments: []*mcp.PromptArgument{{Name: "topic"}}}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		return &mcp.GetPromptResult{Messages: []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: "Topic: " + req.Params.Arguments["topic"]}}}}, nil
	})

	upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstreamServer }, &mcp.StreamableHTTPOptions{}))
	defer upstream.Close()

	name, ns, u := "Ext", "ext", upstream.URL
	_, gw := newExtensionGateway(t, []model.Server{{
		Name: &name, Namespace: &ns, URL: &u, Enabled: true, Status: "healthy", Headers: "{}", ProtocolVersion: model.ProtocolVersion,
	}}, nil)

	updatedCh := make(chan string, 2)
	client := mcp.NewClient(&mcp.Implementation{Name: "client", Version: "1.0.0"}, &mcp.ClientOptions{
		ResourceUpdatedHandler: func(_ context.Context, req *mcp.ResourceUpdatedNotificationRequest) {
			updatedCh <- req.Params.URI
		},
	})
	sess, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: gw.URL + "/mcp", MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	resList, err := sess.ListResources(context.Background(), nil)
	if err != nil || len(resList.Resources) != 1 || resList.Resources[0].URI != "gw://ext/file:///readme.md" {
		t.Fatalf("unexpected ListResources: %+v err=%v", resList, err)
	}
	tplList, err := sess.ListResourceTemplates(context.Background(), nil)
	if err != nil || len(tplList.ResourceTemplates) != 1 || tplList.ResourceTemplates[0].URITemplate != "gw://ext/docs://{slug}" {
		t.Fatalf("unexpected ListResourceTemplates: %+v err=%v", tplList, err)
	}
	readRes, err := sess.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "gw://ext/file:///readme.md"})
	if err != nil || len(readRes.Contents) != 1 || readRes.Contents[0].Text != "# Hello" || readRes.Contents[0].URI != "gw://ext/file:///readme.md" {
		t.Fatalf("unexpected ReadResource: %+v err=%v", readRes, err)
	}

	promptList, err := sess.ListPrompts(context.Background(), nil)
	if err != nil || len(promptList.Prompts) != 1 || promptList.Prompts[0].Name != "ext__summarize" {
		t.Fatalf("unexpected ListPrompts: %+v err=%v", promptList, err)
	}
	promptRes, err := sess.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "ext__summarize", Arguments: map[string]string{"topic": "mcp"}})
	if err != nil || len(promptRes.Messages) != 1 {
		t.Fatalf("unexpected GetPrompt: %+v err=%v", promptRes, err)
	}

	compRes, err := sess.Complete(context.Background(), &mcp.CompleteParams{
		Ref:      &mcp.CompleteReference{Type: "ref/prompt", Name: "ext__summarize"},
		Argument: mcp.CompleteParamsArgument{Name: "topic", Value: "gw"},
	})
	if err != nil || len(compRes.Completion.Values) != 1 || compRes.Completion.Values[0] != "item-gw" {
		t.Fatalf("unexpected Complete: %+v err=%v", compRes, err)
	}

	if err := sess.Subscribe(context.Background(), &mcp.SubscribeParams{URI: "gw://ext/file:///readme.md"}); err != nil {
		t.Fatalf("Subscribe failed: %v", err)
	}
	if err := upstreamServer.ResourceUpdated(context.Background(), &mcp.ResourceUpdatedNotificationParams{URI: "file:///readme.md"}); err != nil {
		t.Fatalf("upstream ResourceUpdated failed: %v", err)
	}
	select {
	case gotURI := <-updatedCh:
		if gotURI != "gw://ext/file:///readme.md" {
			t.Fatalf("expected updated URI gw://ext/file:///readme.md, got %s", gotURI)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for forwarded resource updated notification")
	}
	_ = sess.Unsubscribe(context.Background(), &mcp.UnsubscribeParams{URI: "gw://ext/file:///readme.md"})
}

func TestProgressNotificationForwarding(t *testing.T) {
	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "prog-up", Version: "1.0.0"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	upstreamServer.AddTool(&mcp.Tool{Name: "long", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if tok := req.Params.GetProgressToken(); tok != nil && req.Session != nil {
			_ = req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{
				ProgressToken: tok,
				Progress:      0.5,
				Total:         1.0,
				Message:       "halfway",
			})
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "done"}}}, nil
	})

	upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstreamServer }, &mcp.StreamableHTTPOptions{}))
	defer upstream.Close()

	name, ns, u := "Prog", "prog", upstream.URL
	_, gw := newExtensionGateway(t, []model.Server{{
		Name: &name, Namespace: &ns, URL: &u, Enabled: true, Status: "healthy", Headers: "{}", ProtocolVersion: model.ProtocolVersion,
	}}, []model.Tool{{
		Name:        "long",
		GatewayName: "prog__long",
		Definition:  `{"name":"long","inputSchema":{"type":"object"}}`,
		Enabled:     true,
	}})

	var mu sync.Mutex
	var gotProgress []mcp.ProgressNotificationParams
	client := mcp.NewClient(&mcp.Implementation{Name: "prog-client", Version: "1.0.0"}, &mcp.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
			if req != nil && req.Params != nil {
				mu.Lock()
				gotProgress = append(gotProgress, *req.Params)
				mu.Unlock()
			}
		},
	})
	sess, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: gw.URL + "/mcp", MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	params := &mcp.CallToolParams{Name: "prog__long"}
	params.SetProgressToken("tok-123")
	res, err := sess.CallTool(context.Background(), params)
	if err != nil || len(res.Content) == 0 {
		t.Fatalf("CallTool failed: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(gotProgress)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(gotProgress) == 0 || gotProgress[0].ProgressToken != "tok-123" || gotProgress[0].Message != "halfway" {
		t.Fatalf("expected forwarded progress notification with tok-123, got %+v", gotProgress)
	}
}

func TestSkillsOverMCPAndSHA256Integrity(t *testing.T) {
	skillBody := "---\nname: deploy\n---\nExact skill bytes.\n"
	sum := sha256.Sum256([]byte(skillBody))
	digest := hex.EncodeToString(sum[:])

	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "skill-up", Version: "1.0.0"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Resources: &mcp.ResourceCapabilities{}},
	})
	upstreamServer.AddResource(&mcp.Resource{URI: "skill://deploy/SKILL.md", Name: "deploy", MIMEType: "text/markdown"}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, Text: skillBody}}}, nil
	})
	_ = mcp.AddReceivingCustomMethod(upstreamServer, "skills/list", func(_ context.Context, _ *mcp.ServerSession, _ *mcpclient.SkillsListParams) (*mcpclient.SkillsListResult, error) {
		return &mcpclient.SkillsListResult{Skills: []mcpclient.SkillSummary{{Name: "deploy", Description: "Deploy app", URI: "skill://deploy/SKILL.md", SHA256: digest}}}, nil
	})
	_ = mcp.AddReceivingCustomMethod(upstreamServer, "skills/get", func(_ context.Context, _ *mcp.ServerSession, _ *mcpclient.SkillsGetParams) (*mcpclient.SkillsGetResult, error) {
		return &mcpclient.SkillsGetResult{Name: "deploy", URI: "skill://deploy/SKILL.md", SHA256: digest, Content: skillBody}, nil
	})

	upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstreamServer }, &mcp.StreamableHTTPOptions{Stateless: true}))
	defer upstream.Close()

	name, ns, u := "Skill", "sk", upstream.URL
	_, gw := newExtensionGateway(t, []model.Server{{
		Name: &name, Namespace: &ns, URL: &u, Enabled: true, Status: "healthy", Headers: "{}", ProtocolVersion: model.ProtocolVersion,
	}}, nil)

	client := mcp.NewClient(&mcp.Implementation{Name: "skill-client", Version: "1.0.0"}, nil)
	mcpclient.RegisterCustomClientMethods(client)
	sess, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: gw.URL + "/mcp", MaxRetries: -1, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	listRes, err := mcp.CallCustomMethod[*mcpclient.SkillsListParams, *mcpclient.SkillsListResult](context.Background(), sess, "skills/list", &mcpclient.SkillsListParams{})
	if err != nil || len(listRes.Skills) != 1 || listRes.Skills[0].Name != "sk__deploy" || listRes.Skills[0].URI != "skill://sk/deploy/SKILL.md" {
		t.Fatalf("unexpected skills/list: %+v err=%v", listRes, err)
	}
	getRes, err := mcp.CallCustomMethod[*mcpclient.SkillsGetParams, *mcpclient.SkillsGetResult](context.Background(), sess, "skills/get", &mcpclient.SkillsGetParams{Name: "sk__deploy"})
	if err != nil || getRes.Content != skillBody || getRes.SHA256 != digest {
		t.Fatalf("unexpected skills/get: %+v err=%v", getRes, err)
	}
	resRead, err := sess.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "skill://sk/deploy/SKILL.md"})
	if err != nil || len(resRead.Contents) != 1 || resRead.Contents[0].Text != skillBody {
		t.Fatalf("expected verbatim skill bytes, got %+v err=%v", resRead, err)
	}
}

func TestMCPAppsUIResourceRewriteAndRead(t *testing.T) {
	const widgetHTML = "<html><body><h1>Chart</h1></body></html>"
	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "ui-up", Version: "1.0.0"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Resources: &mcp.ResourceCapabilities{}},
	})
	upstreamServer.AddResource(&mcp.Resource{URI: "ui://chart/view.html", Name: "chart-ui", MIMEType: "text/html;profile=mcp-app"}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "text/html;profile=mcp-app", Text: widgetHTML}}}, nil
	})
	upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstreamServer }, &mcp.StreamableHTTPOptions{Stateless: true}))
	defer upstream.Close()

	name, ns, u := "App", "app", upstream.URL
	_, gw := newExtensionGateway(t, []model.Server{{
		Name: &name, Namespace: &ns, URL: &u, Enabled: true, Status: "healthy", Headers: "{}", ProtocolVersion: model.ProtocolVersion,
	}}, []model.Tool{{
		Name:        "chart",
		GatewayName: "app__chart",
		Definition:  `{"name":"chart","_meta":{"ui":{"resourceUri":"ui://chart/view.html"}},"inputSchema":{"type":"object"}}`,
		Enabled:     true,
	}})

	client := mcp.NewClient(&mcp.Implementation{Name: "ui-client", Version: "1.0.0"}, nil)
	sess, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: gw.URL + "/mcp", MaxRetries: -1, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	tools, err := sess.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) != 1 {
		t.Fatalf("ListTools failed: %v", err)
	}
	uiObj, _ := tools.Tools[0].Meta["ui"].(map[string]any)
	if uiObj["resourceUri"] != "ui://app/chart/view.html" {
		t.Fatalf("expected rewritten ui://app/chart/view.html, got %+v", tools.Tools[0].Meta)
	}
	readRes, err := sess.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "ui://app/chart/view.html"})
	if err != nil || len(readRes.Contents) != 1 || readRes.Contents[0].Text != widgetHTML || readRes.Contents[0].MIMEType != "text/html;profile=mcp-app" {
		t.Fatalf("unexpected UI resource read: %+v err=%v", readRes, err)
	}
}

func TestTasksLifecycleAndIsolation(t *testing.T) {
	status := "working"
	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "task-up", Version: "1.0.0"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	upstreamServer.AddTool(&mcp.Tool{Name: "build", InputSchema: map[string]any{"type": "object"}}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Meta:    mcp.Meta{"io.modelcontextprotocol/related-task": map[string]any{"taskId": "up-1", "status": status}},
			Content: []mcp.Content{&mcp.TextContent{Text: "accepted"}},
		}, nil
	})
	_ = mcp.AddReceivingCustomMethod(upstreamServer, "tasks/get", func(_ context.Context, _ *mcp.ServerSession, p *mcpclient.TaskGetParams) (*mcpclient.TaskInfo, error) {
		return &mcpclient.TaskInfo{TaskID: p.TaskID, Status: status, StatusMessage: "running"}, nil
	})
	_ = mcp.AddReceivingCustomMethod(upstreamServer, "tasks/result", func(_ context.Context, _ *mcp.ServerSession, p *mcpclient.TaskResultParams) (*mcpclient.TaskResultResponse, error) {
		return &mcpclient.TaskResultResponse{TaskID: p.TaskID, Status: "completed", Result: json.RawMessage(`{"artifact":"ok"}`)}, nil
	})
	_ = mcp.AddReceivingCustomMethod(upstreamServer, "tasks/cancel", func(_ context.Context, _ *mcp.ServerSession, p *mcpclient.TaskCancelParams) (*mcpclient.TaskInfo, error) {
		status = "cancelled"
		return &mcpclient.TaskInfo{TaskID: p.TaskID, Status: "cancelled"}, nil
	})

	upstream := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return upstreamServer }, &mcp.StreamableHTTPOptions{Stateless: true}))
	defer upstream.Close()

	name, ns, u := "Task", "tsk", upstream.URL
	svc, base := newExtensionGateway(t, []model.Server{{
		Name: &name, Namespace: &ns, URL: &u, Enabled: true, Status: "healthy", Headers: "{}", ProtocolVersion: model.ProtocolVersion,
	}}, []model.Tool{{
		Name:        "build",
		GatewayName: "tsk__build",
		Definition:  `{"name":"build","inputSchema":{"type":"object"}}`,
		Enabled:     true,
	}})

	// Exercise the underlying lifecycle with a verified owner. Enterprise HTTP disables tasks.
	approved := true
	_, e := svc.EnterprisePolicies.UpsertPolicy(t.Context(), "test", enterprise.PolicyUpsertInput{
		Slug: ns, GatewayName: "tsk__build", AllowedDepartments: []string{"*"}, Approved: &approved, RiskLevel: enterprise.RiskReadPublic, AllowedRoles: []string{"employee"},
	})
	if e != nil {
		t.Fatal(e)
	}
	owner := enterprise.Principal{TenantID: "tenant", UserID: "user", SessionID: "session", DeviceID: "device", Slug: ns, Roles: []string{"employee"}}
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base.Config.Handler.ServeHTTP(w, r.WithContext(enterprise.WithPrincipal(r.Context(), owner)))
	}))
	defer gw.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "task-client", Version: "1.0.0"}, nil)
	mcpclient.RegisterCustomClientMethods(client)
	sess, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: gw.URL + "/mcp", MaxRetries: -1, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	callRes, err := sess.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "tsk__build",
		Meta: mcp.Meta{"io.modelcontextprotocol/tasks": map[string]any{"ttl": 60000}},
	})
	if err != nil {
		t.Fatalf("CallTool failed: %v", err)
	}
	related, _ := callRes.Meta["io.modelcontextprotocol/related-task"].(map[string]any)
	gwTaskID, _ := related["taskId"].(string)
	if !strings.HasPrefix(gwTaskID, "tsk_") {
		t.Fatalf("expected gateway taskId tsk_..., got %+v", callRes.Meta)
	}

	for _, field := range []string{"tenant", "user", "session", "slug", "empty"} {
		stranger := owner
		switch field {
		case "tenant":
			stranger.TenantID += "2"
		case "user":
			stranger.UserID += "2"
		case "session":
			stranger.SessionID += "2"
		case "slug":
			stranger.Slug += "2"
		case "empty":
			stranger = enterprise.Principal{}
		}
		ctx := enterprise.WithPrincipal(t.Context(), stranger)
		if _, e := svc.Repo.TaskByID(ctx, gwTaskID); e == nil {
			t.Fatal("cross-owner read", field)
		}
		if _, e := svc.CancelTaskByID(ctx, gwTaskID); e == nil {
			t.Fatal("cross-owner cancel", field)
		}
		if e := svc.Repo.UpdateTask(ctx, gwTaskID, map[string]any{"status": "cancelled"}); e == nil {
			t.Fatal("cross-owner update", field)
		}
		sub, _ := repo.TaskOwner(ctx)
		rows, e := svc.Repo.ListTasks(ctx, "global", sub, 10)
		if len(rows) > 0 || field == "empty" && e == nil {
			t.Fatal("unscoped list", field)
		}
	}
	if _, err := svc.Repo.ListTasks(t.Context(), "global", "", 10); err == nil {
		t.Fatal("anonymous list")
	}
	listed, err := mcp.CallCustomMethod[*mcpclient.TaskListParams, *mcpclient.TaskListResult](context.Background(), sess, "tasks/list", &mcpclient.TaskListParams{})
	if err != nil || len(listed.Tasks) != 1 || listed.Tasks[0].TaskID != gwTaskID {
		t.Fatalf("unexpected tasks/list: %+v err=%v", listed, err)
	}
	got, err := mcp.CallCustomMethod[*mcpclient.TaskGetParams, *mcpclient.TaskInfo](context.Background(), sess, "tasks/get", &mcpclient.TaskGetParams{TaskID: gwTaskID})
	if err != nil || got.TaskID != gwTaskID || got.Status != "working" {
		t.Fatalf("unexpected tasks/get: %+v err=%v", got, err)
	}
	resOut, err := mcp.CallCustomMethod[*mcpclient.TaskResultParams, *mcpclient.TaskResultResponse](context.Background(), sess, "tasks/result", &mcpclient.TaskResultParams{TaskID: gwTaskID})
	if err != nil || resOut.TaskID != gwTaskID || !strings.Contains(string(resOut.Result), "artifact") {
		t.Fatalf("unexpected tasks/result: %+v err=%v", resOut, err)
	}
	canceled, err := mcp.CallCustomMethod[*mcpclient.TaskCancelParams, *mcpclient.TaskInfo](context.Background(), sess, "tasks/cancel", &mcpclient.TaskCancelParams{TaskID: gwTaskID})
	if err != nil || canceled.Status != "cancelled" {
		t.Fatalf("unexpected tasks/cancel: %+v err=%v", canceled, err)
	}
}

func TestLegacySSEUpstreamBridge(t *testing.T) {
	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "legacy-sse", Version: "1.0.0"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	upstreamServer.AddTool(&mcp.Tool{Name: "echo", InputSchema: map[string]any{"type": "object"}}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "from-sse"}}}, nil
	})
	sseUpstream := httptest.NewServer(mcp.NewSSEHandler(func(*http.Request) *mcp.Server { return upstreamServer }, nil))
	svc, gw := newExtensionGateway(t, nil, nil)
	t.Cleanup(func() {
		svc.Close()
		sseUpstream.Close()
	})
	for _, tt := range []string{"sse", "auto"} {
		ns := "sse-" + tt
		saved, err := svc.Save(context.Background(), 0, model.ServerInput{
			Name:          "SSE " + tt,
			Namespace:     ns,
			URL:           sseUpstream.URL,
			TransportType: &tt,
		})
		if err != nil {
			t.Fatalf("save %s failed: %v", tt, err)
		}
		if saved.ToolCount != 1 {
			t.Fatalf("expected 1 synced tool for %s, got %d (err=%s)", tt, saved.ToolCount, saved.LastError)
		}
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "sse-bridge-client", Version: "1.0.0"}, nil)
	sess, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: gw.URL + "/mcp", MaxRetries: -1, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "sse-auto__echo"})
	if err != nil || len(res.Content) == 0 || res.Content[0].(*mcp.TextContent).Text != "from-sse" {
		t.Fatalf("expected from-sse via SSE bridge, got %+v err=%v", res, err)
	}
}

func TestOpenAPIServerEndToEnd(t *testing.T) {
	restAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/users/42" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 42, "name": "Alice"})
			return
		}
		http.NotFound(w, r)
	}))
	defer restAPI.Close()

	spec := `{
		"openapi": "3.0.3",
		"servers": [{"url": "` + restAPI.URL + `/v1"}],
		"paths": {
			"/users/{id}": {
				"get": {
					"operationId": "getUser",
					"parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}]
				}
			}
		}
	}`

	svc, gw := newExtensionGateway(t, nil, nil)
	// Test /api/v1/openapi/preview endpoint
	previewReq, _ := http.NewRequest(http.MethodPost, gw.URL+"/api/v1/openapi/preview", strings.NewReader(`{"openapiSpec":`+mustJSON(spec)+`}`))
	previewReq.Header.Set("Content-Type", "application/json")
	previewResp, err := http.DefaultClient.Do(previewReq)
	if err != nil || previewResp.StatusCode != http.StatusOK {
		t.Fatalf("openapi preview failed: status=%v err=%v", previewResp, err)
	}
	_ = previewResp.Body.Close()

	tt := "openapi"
	saved, err := svc.Save(context.Background(), 0, model.ServerInput{
		Name:          "Users REST",
		Namespace:     "users",
		TransportType: &tt,
		OpenAPISpec:   &spec,
	})
	if err != nil {
		t.Fatalf("save openapi server failed: %v", err)
	}
	if saved.ToolCount != 1 {
		t.Fatalf("expected 1 projected tool, got %d", saved.ToolCount)
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "oa-client", Version: "1.0.0"}, nil)
	sess, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: gw.URL + "/mcp", MaxRetries: -1, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	listRes, err := sess.ListTools(context.Background(), nil)
	if err != nil || len(listRes.Tools) != 1 {
		t.Fatalf("ListTools failed: %v", err)
	}
	if listRes.Tools[0].Meta != nil && listRes.Tools[0].Meta["veken.openapi"] != nil {
		t.Fatalf("expected veken.openapi stripped from tools/list, got %+v", listRes.Tools[0].Meta)
	}
	callRes, err := sess.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "users__getUser",
		Arguments: map[string]any{"id": "42"},
	})
	if err != nil {
		t.Fatalf("CallTool failed: %v", err)
	}
	structured, _ := callRes.StructuredContent.(map[string]any)
	if structured["name"] != "Alice" {
		t.Fatalf("expected Alice from REST API, got %+v", callRes)
	}
}

func mustJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
