package service

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	infradb "github.com/veken/veken-mcp-gateway/internal/base/infra/db"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"gorm.io/gorm"
)

func virtualServiceDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, closeDB, err := infradb.ProvideService(&infra.DbCfg{Path: filepath.Join(t.TempDir(), "virtual.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeDB)
	return db
}

func virtualServiceGateway(t *testing.T) *Gateway {
	t.Helper()
	return &Gateway{Repo: repo.NewGateway(virtualServiceDB(t), nil)}
}

func virtualServiceServer(t *testing.T, db *gorm.DB, name, namespace string, enabled bool) model.Server {
	t.Helper()
	url := "http://example.invalid/mcp"
	server := model.Server{Name: &name, Namespace: &namespace, URL: &url, Enabled: enabled, Status: "healthy", Headers: "{}"}
	if err := db.Create(&server).Error; err != nil {
		t.Fatal(err)
	}
	return server
}

func virtualServiceTool(t *testing.T, db *gorm.DB, server model.Server, name string, enabled bool) model.Tool {
	t.Helper()
	tool := model.Tool{ServerId: server.Id, Name: name, GatewayName: model.GatewayName(*server.Namespace, name), Definition: `{"name":"` + name + `","inputSchema":{"type":"object"}}`, Enabled: enabled}
	if err := db.Create(&tool).Error; err != nil {
		t.Fatal(err)
	}
	return tool
}

func TestDeriveSlug(t *testing.T) {
	cases := map[string]string{
		"Frontend Tools":    "frontend-tools",
		"  Hello, World!  ": "hello-world",
		"前端工具":              "",
		"---":               "",
		"a":                 "a",
		"é":                 "",
		"Café Tools":        "caf-tools",
		"Ｆｏｏ":               "",
	}
	for input, want := range cases {
		if got := DeriveSlug(input); got != want {
			t.Errorf("DeriveSlug(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestPreviewVirtualMCP(t *testing.T) {
	svc := virtualServiceGateway(t)
	a := virtualServiceServer(t, svc.Repo.DB, "A", "a", true)
	b := virtualServiceServer(t, svc.Repo.DB, "B", "b", false)
	virtualServiceTool(t, svc.Repo.DB, a, "echo", true)
	virtualServiceTool(t, svc.Repo.DB, a, "hidden", false)
	virtualServiceTool(t, svc.Repo.DB, b, "query", true)

	preview, err := svc.PreviewVirtualMCP(context.Background(), model.VirtualMCPInput{Sources: []model.VirtualMCPSourceInput{
		{ServerId: a.Id, Mode: model.VirtualMCPSourceModeAll},
		{ServerId: b.Id, Mode: model.VirtualMCPSourceModeSelected, ToolNames: []string{"query", "gone"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if preview.ToolCount != 1 || preview.InvalidToolCount != 1 || preview.InvalidSourceCount != 0 || len(preview.Warnings) == 0 {
		t.Fatalf("preview = %+v", preview)
	}
	if len(preview.Tools) != 1 || preview.Tools[0].GatewayName != "a__echo" {
		t.Fatalf("preview tools = %+v", preview.Tools)
	}

	missing, err := svc.PreviewVirtualMCP(context.Background(), model.VirtualMCPInput{Sources: []model.VirtualMCPSourceInput{{ServerId: 999, Mode: model.VirtualMCPSourceModeAll}}})
	if err != nil {
		t.Fatal(err)
	}
	if missing.InvalidSourceCount != 1 {
		t.Fatalf("missing preview = %+v", missing)
	}
}

func TestSaveVirtualMCPValidationAndVersioning(t *testing.T) {
	svc := virtualServiceGateway(t)
	a := virtualServiceServer(t, svc.Repo.DB, "A", "a", true)
	b := virtualServiceServer(t, svc.Repo.DB, "B", "b", true)
	virtualServiceTool(t, svc.Repo.DB, a, "echo", true)
	virtualServiceTool(t, svc.Repo.DB, b, "query", true)

	created, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{
		Name: "Frontend Tools",
		Sources: []model.VirtualMCPSourceInput{
			{ServerId: a.Id, Mode: model.VirtualMCPSourceModeAll},
			{ServerId: b.Id, Mode: model.VirtualMCPSourceModeSelected, ToolNames: []string{"query"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Slug != "frontend-tools" || created.SourceCount != 2 || created.EffectiveToolCount != 2 {
		t.Fatalf("created = %+v", created)
	}
	version := created.Version.Int64
	if version == 0 {
		t.Fatal("created version is zero")
	}

	updated, err := svc.SaveVirtualMCP(context.Background(), created.Id, model.VirtualMCPInput{
		Id:          created.Id,
		Version:     &version,
		Name:        "Frontend Tools",
		Description: "changed",
		Sources: []model.VirtualMCPSourceInput{
			{ServerId: a.Id, Mode: model.VirtualMCPSourceModeSelected, ToolNames: []string{"echo"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Description != "changed" || updated.SourceCount != 1 || updated.EffectiveToolCount != 1 {
		t.Fatalf("updated = %+v", updated)
	}
	if updated.Version.Int64 <= version {
		t.Fatalf("version did not advance: %d -> %d", version, updated.Version.Int64)
	}

	stale := version
	if _, err := svc.SaveVirtualMCP(context.Background(), created.Id, model.VirtualMCPInput{Id: created.Id, Version: &stale, Name: "Frontend Tools", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeAll}}}); !errors.As(err, new(ConflictError)) {
		t.Fatalf("stale update error = %v", err)
	}

	currentVersion := updated.Version.Int64
	if _, err := svc.SaveVirtualMCP(context.Background(), created.Id, model.VirtualMCPInput{Id: created.Id, Version: &currentVersion, Name: "Frontend Tools", Slug: "other", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeAll}}}); err == nil {
		t.Fatal("slug change was accepted")
	}

	if _, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{Name: "前端工具", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeAll}}}); err == nil {
		t.Fatal("Chinese-only name accepted without slug")
	}

	if _, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{Name: "Duplicate", Slug: "frontend-tools", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeAll}}}); !errors.As(err, new(ConflictError)) {
		t.Fatalf("duplicate slug error = %v", err)
	}

	if _, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{Name: "Bad", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeSelected, ToolNames: []string{"ghost"}}}}); err == nil {
		t.Fatal("unknown tool accepted")
	}

	if _, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{Name: "Bad", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeAll, ToolNames: []string{"echo"}}}}); err == nil {
		t.Fatal("all mode with tool names accepted")
	}
}

func TestSaveVirtualMCPSlugDerivation(t *testing.T) {
	svc := virtualServiceGateway(t)
	a := virtualServiceServer(t, svc.Repo.DB, "A", "a", true)

	first, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{Name: "Demo!", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeAll}}})
	if err != nil {
		t.Fatal(err)
	}
	if first.Slug != "demo" {
		t.Fatalf("first slug = %q", first.Slug)
	}
	second, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{Name: "Demo?", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeAll}}})
	if err != nil {
		t.Fatal(err)
	}
	if second.Slug != "demo-2" {
		t.Fatalf("second slug = %q", second.Slug)
	}
	if _, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{Name: "123 Tools", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeAll}}}); err == nil {
		t.Fatal("numeric derived slug was accepted")
	}
}

func TestSaveVirtualMCPRetainsExistingInvalidSelections(t *testing.T) {
	svc := virtualServiceGateway(t)
	a := virtualServiceServer(t, svc.Repo.DB, "A", "a", true)
	query := virtualServiceTool(t, svc.Repo.DB, a, "query", true)

	created, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{Name: "Ops", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeSelected, ToolNames: []string{"query"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Repo.DB.Unscoped().Delete(&model.Tool{}, query.Id).Error; err != nil {
		t.Fatal(err)
	}
	version := created.Version.Int64
	updated, err := svc.SaveVirtualMCP(context.Background(), created.Id, model.VirtualMCPInput{Id: created.Id, Version: &version, Name: "Ops", Description: "kept", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeSelected, ToolNames: []string{"query"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if updated.InvalidToolCount != 1 || updated.EffectiveToolCount != 0 {
		t.Fatalf("updated = %+v", updated)
	}
	version = updated.Version.Int64
	if _, err := svc.SaveVirtualMCP(context.Background(), created.Id, model.VirtualMCPInput{Id: created.Id, Version: &version, Name: "Ops", Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeSelected, ToolNames: []string{"query", "ghost"}}}}); err == nil {
		t.Fatal("new invalid selection accepted")
	}
}

func TestSaveVirtualMCPSlugCollisionLength(t *testing.T) {
	svc := virtualServiceGateway(t)
	a := virtualServiceServer(t, svc.Repo.DB, "A", "a", true)
	base := strings.Repeat("a", 48)
	for i := 1; i <= 10; i++ {
		created, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{
			Name:    fmt.Sprintf("%s!%s", base, strings.Repeat("!", i)),
			Sources: []model.VirtualMCPSourceInput{{ServerId: a.Id, Mode: model.VirtualMCPSourceModeAll}},
		})
		if err != nil {
			t.Fatal(err)
		}
		want := base
		if i > 1 {
			suffix := fmt.Sprintf("-%d", i)
			want = base[:48-len(suffix)] + suffix
		}
		if created.Slug != want || !virtualMCPSlugPattern.MatchString(created.Slug) {
			t.Fatalf("slug = %q, want %q", created.Slug, want)
		}
	}
}

func TestSaveVirtualMCPLargeSelections(t *testing.T) {
	svc := virtualServiceGateway(t)
	inputs := []model.VirtualMCPSourceInput{}
	for n := 0; n < 3; n++ {
		server := virtualServiceServer(t, svc.Repo.DB, fmt.Sprintf("Source %d", n), fmt.Sprintf("s%d", n), true)
		tools := make([]model.Tool, 4000)
		names := make([]string, len(tools))
		for j := range tools {
			name := fmt.Sprintf("tool_%d", j)
			names[j] = name
			tools[j] = model.Tool{ServerId: server.Id, Name: name, GatewayName: model.GatewayName(*server.Namespace, name), Definition: `{"inputSchema":{"type":"object"}}`, Enabled: true}
		}
		if err := svc.Repo.DB.CreateInBatches(&tools, 100).Error; err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, model.VirtualMCPSourceInput{ServerId: server.Id, Mode: model.VirtualMCPSourceModeSelected, ToolNames: names})
	}
	created, err := svc.SaveVirtualMCP(context.Background(), 0, model.VirtualMCPInput{Name: "Large", Sources: inputs})
	if err != nil {
		t.Fatal(err)
	}
	if created.ConfiguredToolCount != 12000 || created.EffectiveToolCount != 12000 {
		t.Fatalf("created counts = %+v", created.VirtualMCPRow)
	}
	for i := range inputs {
		inputs[i].ToolNames = inputs[i].ToolNames[1:]
	}
	version := created.Version.Int64
	updated, err := svc.SaveVirtualMCP(context.Background(), created.Id, model.VirtualMCPInput{Name: "Large", Version: &version, Sources: inputs})
	if err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := svc.Repo.DB.Model(&model.VirtualMCPSourceTool{}).Where("virtual_mcp_id = ?", created.Id).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 11997 || updated.EffectiveToolCount != 11997 {
		t.Fatalf("updated selected=%d effective=%d", count, updated.EffectiveToolCount)
	}
}
