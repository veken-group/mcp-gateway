package service

import (
	"encoding/json"
	"testing"

	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func TestGovernanceDriftAndExactMembership(t *testing.T) {
	g := virtualServiceGateway(t)
	db := g.Repo.DB
	ctx := t.Context()
	g.EnterpriseCfg.Enabled = true
	var err error
	g.EnterprisePolicies, err = enterprise.NewPolicyStore(db, false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := enterprise.NewPolicyStore(db, false)
	if err != nil {
		t.Fatal(err)
	}
	server := virtualServiceServer(t, db, "Docs", "docs", true)
	if err := db.Model(&server).Updates(map[string]any{"publish_mode": "manual", "mcp_alias": "library"}).Error; err != nil {
		t.Fatal(err)
	}
	original := catalogTool("read", "v1")
	other := catalogTool("hidden", "unchanged")
	server = observeTest(t, g, server.Id, original, other)
	vm := model.VirtualMCP{Name: "Curated", Slug: "curated", Enabled: true}
	if err := db.Create(&vm).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.VirtualMCPSource{VirtualMCPId: vm.Id, ServerId: server.Id, Mode: model.VirtualMCPSourceModeSelected}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.VirtualMCPSourceTool{VirtualMCPId: vm.Id, ServerId: server.Id, ToolName: "read"}).Error; err != nil {
		t.Fatal(err)
	}
	p := enterprise.Principal{UserID: "u", Roles: []string{"employee"}}
	yes := true
	approve := func(slug, tool string, depts []string) *enterprise.EnterpriseToolPolicy {
		prev := second.CurrentPolicyVersion()
		row, err := g.EnterprisePolicies.UpsertPolicy(ctx, "reviewer", enterprise.PolicyUpsertInput{Slug: slug, GatewayName: tool, Approved: &yes, AllowedRoles: p.Roles, AllowedDepartments: depts})
		if err != nil || row.PolicyVersion <= prev || second.CurrentPolicyVersion() != row.PolicyVersion || len(row.ApprovedToolRevision) != 64 {
			t.Fatalf("revision: %v %+v", err, row)
		}
		return row
	}
	approve("library", "docs__read", []string{})
	eps, _, err := g.EnterpriseCatalog(ctx, p, "", false)
	if err != nil || len(eps) != 0 {
		t.Fatal("empty departments did not deny", eps, err)
	}
	slugs := []string{"docs", "library", "curated"}
	approveAll := func() {
		for _, slug := range slugs {
			approve(slug, "docs__read", []string{"*"})
		}
	}
	approveAll()
	approve("curated", "docs__hidden", []string{"*"})
	eps, _, err = g.EnterpriseCatalog(ctx, p, "", false)
	if err != nil || len(eps) != 2 || eps[0].Slug != "curated" || eps[1].Slug != "library" || len(eps[0].Tools) != 1 || eps[0].Tools[0].GatewayName != "docs__read" {
		t.Fatal("wrong effective audience", eps, err)
	}
	forbidden := "/mcp/veken-policy"
	if g.assignServerMCPPath(ctx, &server, server.Id, model.ServerInput{Namespace: "docs", MCPPath: &forbidden}) == nil {
		t.Fatal("reserved slug allowed")
	}
	frozen := func(prev int64) {
		for _, slug := range slugs {
			pol, err := second.LookupPolicy(ctx, slug, "docs__read")
			if err != nil || pol.Approved || pol.UpdatedBy != "schema-drift" || pol.PolicyVersion <= prev {
				t.Fatalf("not frozen %s: %+v %v", slug, pol, err)
			}
		}
	}
	for _, change := range []string{
		`{"name":"read","description":"v2","inputSchema":{"type":"object"}}`,
		`{"name":"read","description":"v1","inputSchema":{"type":"object"},"annotations":{"readOnlyHint":true}}`,
		`{"name":"read","description":"v1","inputSchema":{"type":"object","required":["key"]}}`,
		"",
	} {
		prev := second.CurrentPolicyVersion()
		directory := []model.CatalogTool{other}
		if change != "" {
			directory = append(directory, model.CatalogTool{Name: "read", Definition: json.RawMessage(change)})
		}
		observed := observeTest(t, g, server.Id, directory...)
		if observed.PendingCatalogId == 0 {
			t.Fatal("manual publication bypassed")
		}
		frozen(prev)
		if change != "" {
			row := approve("library", "docs__read", []string{"*"})
			var tool model.Tool
			if err := db.First(&tool, "gateway_name=?", "docs__read").Error; err != nil {
				t.Fatal(err)
			}
			if row.ApprovedToolRevision == toolFingerprint(tool) {
				t.Fatal("approved stale published definition")
			}
			d, err := g.EvaluateInvocation(ctx, p, enterprise.ToolInvocation{VirtualMCPSlug: "library", GatewayToolName: "docs__read"})
			if err != nil || d.Allowed {
				t.Fatal("stale definition executable")
			}
		}
		observeTest(t, g, server.Id, original, other)
		frozen(prev)
		approveAll()
	}
	if err := db.Model(&model.Tool{}).Where("gateway_name=?", "docs__read").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	eps, _, err = g.EnterpriseCatalog(ctx, p, "", false)
	if err != nil || len(eps) != 0 {
		t.Fatal("disabled tool visible", eps, err)
	}
}

func TestUnsupportedHeaderTool(t *testing.T) {
	g := virtualServiceGateway(t)
	db := g.Repo.DB
	s := virtualServiceServer(t, db, "Docs", "docs", true)
	tool := virtualServiceTool(t, db, s, "read", true)
	definition := `{"name":"read","inputSchema":{"type":"object","properties":{"id":{"type":"string","x-mcp-header":"Id"}}}}`
	if err := db.Model(&tool).Update("definition", definition).Error; err != nil {
		t.Fatal(err)
	}
	store, err := enterprise.NewPolicyStore(db, false)
	if err != nil {
		t.Fatal(err)
	}
	g.EnterprisePolicies = store
	yes := true
	_, err = store.UpsertPolicy(t.Context(), "admin", enterprise.PolicyUpsertInput{Slug: "docs", GatewayName: tool.GatewayName, Approved: &yes, AllowedRoles: []string{"*"}, AllowedDepartments: []string{"*"}})
	if err != nil {
		t.Fatal(err)
	}
	d, err := g.EvaluateInvocation(t.Context(), enterprise.Principal{}, enterprise.ToolInvocation{VirtualMCPSlug: "docs", GatewayToolName: tool.GatewayName})
	if err != nil || d.Allowed || d.ReasonCode != "UNSUPPORTED_PARAM_HEADER" {
		t.Fatal(d, err)
	}
}
