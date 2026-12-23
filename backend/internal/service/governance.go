package service

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/security"
)

type ToolVerdict struct {
	ToolID        string               `json:"tool_id"`
	Slug          string               `json:"slug"`
	GatewayName   string               `json:"gateway_name"`
	Visible       bool                 `json:"visible"`
	Decision      string               `json:"decision"`
	ReasonCode    string               `json:"reason_code"`
	RiskLevel     enterprise.RiskLevel `json:"risk_level"`
	PolicyVersion int64                `json:"policy_version"`
	ToolRevision  string               `json:"tool_revision"`
}
type EmployeeEndpoint struct {
	Slug  string        `json:"slug"`
	Name  string        `json:"name"`
	Path  string        `json:"path"`
	Tools []ToolVerdict `json:"tools"`
}
type governedEntry struct {
	slug, name, scope string
	enabled           bool
	tools             []model.Tool
}

// Use the same alias and effective membership as NamedMCP, never an
// implicit fallback from an alias to a namespace policy.
func (g *Gateway) governedEntries(ctx context.Context, slug string, all bool) ([]governedEntry, error) {
	var entries []governedEntry
	cfg := g.EnterpriseCfg
	if cfg.IsBuiltinPolicyEnabled() && (slug == "" || slug == cfg.PolicySlug()) {
		entries = append(entries, governedEntry{cfg.PolicySlug(), "Sample handbook and help desk", "builtin:" + cfg.PolicySlug(), true, enterprise.BuiltinTools()})
	}
	if cfg.ReservedSlug(slug) {
		return entries, nil
	}
	db := g.Repo.DB.WithContext(ctx)
	servers := []model.Server{}
	virtuals := []model.VirtualMCP{}
	sq := db.Select("id,name,namespace,mcp_alias,enabled")
	vq := db.Select("id,name,slug,enabled")
	if slug != "" {
		sq = sq.Where("COALESCE(NULLIF(mcp_alias,''),namespace)=?", slug)
		vq = vq.Where("slug=?", slug)
	}
	if err := sq.Find(&servers).Error; err != nil {
		return nil, err
	}
	if err := vq.Find(&virtuals).Error; err != nil {
		return nil, err
	}
	for _, s := range servers {
		key := strings.TrimPrefix(s.EntryPath(), "/mcp/")
		if cfg.ReservedSlug(key) {
			continue
		}
		entries = append(entries, governedEntry{key, valueOrEmpty(s.Name), "server:" + stringUint(s.Id), s.Enabled, nil})
	}
	for _, v := range virtuals {
		if !cfg.ReservedSlug(v.Slug) {
			entries = append(entries, governedEntry{v.Slug, v.Name, "virtual:" + stringUint(v.Id), v.Enabled, nil})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].slug < entries[j].slug })
	for i := range entries {
		e := &entries[i]
		if i > 0 && entries[i-1].slug == e.slug {
			return nil, ErrConflict
		}
		if e.tools != nil || !e.enabled && !all {
			continue
		}
		if all && strings.HasPrefix(e.scope, "server:") {
			if err := db.Where("server_id=?", strings.TrimPrefix(e.scope, "server:")).Order("gateway_name").Find(&e.tools).Error; err != nil {
				return nil, err
			}
		} else {
			resolved, err := g.resolveSearchScope(ctx, e.scope, !all)
			if err != nil {
				return nil, err
			}
			e.tools = resolved.Tools
		}
	}
	return entries, nil
}

func visible(d enterprise.ToolDecision) bool {
	return !d.Indeterminate && (d.Allowed || d.ReasonCode == "APPROVAL_REQUIRED")
}

// EvaluateInvocation is repeatable and read-only. Neither credentials nor
// approval tickets are involved in evaluating membership, policy and CEL.
func (g *Gateway) EvaluateInvocation(ctx context.Context, p enterprise.Principal, inv enterprise.ToolInvocation) (enterprise.ToolDecision, error) {
	if inv.VirtualMCPSlug == "" || p.Slug != "" && p.Slug != inv.VirtualMCPSlug || g.EnterprisePolicies == nil {
		return enterprise.ToolDecision{ReasonCode: "INVALID_SCOPE"}, nil
	}
	entries, err := g.governedEntries(ctx, inv.VirtualMCPSlug, false)
	if err != nil {
		return enterprise.ToolDecision{ReasonCode: "CATALOG_ERROR", Indeterminate: true}, err
	}
	for _, e := range entries {
		for _, t := range e.tools {
			if t.GatewayName == inv.GatewayToolName {
				policies, err := g.Repo.ListEnabledAccessPolicies(ctx)
				if err != nil {
					return enterprise.ToolDecision{ReasonCode: "CEL_UNAVAILABLE", Indeterminate: true}, err
				}
				pol, err := g.EnterprisePolicies.LookupPolicy(ctx, e.slug, t.GatewayName)
				if err != nil {
					return enterprise.ToolDecision{Indeterminate: true, ReasonCode: "POLICY_LOOKUP_ERROR"}, err
				}
				return g.evaluateTool(p, inv, e, t, policies, pol), nil
			}
		}
	}
	return enterprise.ToolDecision{ReasonCode: "TOOL_UNREGISTERED_DEFAULT_DENY", RiskLevel: enterprise.RiskWriteHigh}, nil
}

func (g *Gateway) evaluateTool(p enterprise.Principal, inv enterprise.ToolInvocation, e governedEntry, t model.Tool, policies []model.AccessPolicy, pol *enterprise.EnterpriseToolPolicy) enterprise.ToolDecision {
	inv.ToolRevision = toolFingerprint(t)
	d := enterprise.EvaluateInvocation(p, inv, pol)
	d.ToolRevision = inv.ToolRevision
	deny := func(code string) enterprise.ToolDecision {
		d.Allowed = false
		d.RequiresApproval = false
		d.ReasonCode = code
		return d
	}
	if !e.enabled || !t.Enabled {
		return deny("DISABLED")
	}
	if !visible(d) {
		return d
	}
	var def mcp.Tool
	if json.Unmarshal([]byte(t.Definition), &def) != nil || def.InputSchema == nil {
		d.Indeterminate = true
		return deny("INVALID_SCHEMA")
	}
	if headerAnnotation(def.InputSchema) {
		return deny("UNSUPPORTED_PARAM_HEADER")
	}
	typ, _, _ := strings.Cut(e.scope, ":")
	ns, _, _ := strings.Cut(t.GatewayName, "__")
	if t.ServerId == 0 {
		ns = e.slug
	}
	input := security.EvalInput{Principal: p.SecurityPrincipal(), EntryScope: e.scope, EntryType: typ, EntrySlug: e.slug, ToolName: t.GatewayName, UpstreamToolName: t.Name, Namespace: ns, ServerID: t.ServerId}
	if a := def.Annotations; a != nil {
		input.ReadOnly = a.ReadOnlyHint
		input.Destructive = a.DestructiveHint != nil && *a.DestructiveHint
	}
	for _, action := range []string{"list", "call"} {
		input.Action = action
		allowed, _, err := g.getPolicyEngine().Evaluate(policies, input)
		if err != nil {
			d.Indeterminate = true
			return deny("CEL_ERROR")
		}
		if !allowed {
			return deny("CEL_DENIED")
		}
	}
	if inv.CanonicalArgs != nil && validateToolTestArguments(t.Definition, inv.CanonicalArgs) != nil {
		return deny("INVALID_ARGUMENTS")
	}
	return d
}
func headerAnnotation(schema any) bool {
	switch x := schema.(type) {
	case map[string]any:
		for k, v := range x {
			if strings.EqualFold(k, "x-mcp-header") || headerAnnotation(v) {
				return true
			}
		}
	case []any:
		for _, v := range x {
			if headerAnnotation(v) {
				return true
			}
		}
	}
	return false
}

func (g *Gateway) EnterpriseCatalog(ctx context.Context, p enterprise.Principal, slug string, simulate bool) ([]EmployeeEndpoint, []ToolVerdict, error) {
	entries, err := g.governedEntries(ctx, slug, simulate)
	if err != nil {
		return nil, nil, err
	}
	policies, err := g.Repo.ListEnabledAccessPolicies(ctx)
	if err != nil {
		return nil, nil, err
	}
	registered, err := g.EnterprisePolicies.ListPolicies(ctx)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]*enterprise.EnterpriseToolPolicy, len(registered))
	for i := range registered {
		byID[registered[i].ToolID] = &registered[i]
	}
	endpoints := []EmployeeEndpoint{}
	verdicts := []ToolVerdict{}
	for _, entry := range entries {
		ep := EmployeeEndpoint{Slug: entry.slug, Name: entry.name, Path: "/proxy/mcp/" + entry.slug, Tools: []ToolVerdict{}}
		for _, tool := range entry.tools {
			inv := enterprise.ToolInvocation{VirtualMCPSlug: entry.slug, GatewayToolName: tool.GatewayName}
			d := g.evaluateTool(p, inv, entry, tool, policies, byID[enterprise.MakeToolID(entry.slug, tool.GatewayName)])
			row := ToolVerdict{enterprise.MakeToolID(entry.slug, tool.GatewayName), entry.slug, tool.GatewayName, visible(d), d.Decision(), d.ReasonCode, d.RiskLevel, d.PolicyVersion, d.ToolRevision}
			if simulate {
				verdicts = append(verdicts, row)
			}
			if row.Visible {
				ep.Tools = append(ep.Tools, row)
			}
		}
		if len(ep.Tools) > 0 {
			endpoints = append(endpoints, ep)
		}
	}
	return endpoints, verdicts, nil
}

func (g *Gateway) FilterVisibleTools(ctx context.Context, p enterprise.Principal, slug string, names []string) ([]string, error) {
	if slug != p.Slug {
		return nil, ErrForbidden
	}
	eps, _, err := g.EnterpriseCatalog(ctx, p, slug, false)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, ep := range eps {
		for _, tool := range ep.Tools {
			allowed[tool.GatewayName] = true
		}
	}
	result := []string{}
	for _, name := range names {
		if allowed[name] {
			result = append(result, name)
		}
	}
	return result, nil
}
func (g *Gateway) RecordDecision(ctx context.Context, p enterprise.Principal, inv enterprise.ToolInvocation, d enterprise.ToolDecision) error {
	if g.EnterprisePolicies == nil {
		return ErrForbidden
	}
	return g.EnterprisePolicies.RecordDecision(ctx, p, inv, d)
}

func (g *Gateway) CheckApproval(ctx context.Context, p enterprise.Principal, inv enterprise.ToolInvocation) (bool, error) {
	return g.EnterprisePolicies.CheckApproval(ctx, p, inv)
}

func (g *Gateway) DispatchInvocation(ctx context.Context, p enterprise.Principal, inv enterprise.ToolInvocation) error {
	d, err := g.EvaluateInvocation(ctx, p, inv)
	if err != nil || !visible(d) {
		_ = g.RecordDecision(ctx, p, inv, d)
		return ErrForbidden
	}
	if err := g.EnterprisePolicies.CommitInvocation(ctx, p, inv, d); err != nil {
		return ErrForbidden
	}
	return nil
}

func (g *Gateway) dispatchGate(ctx context.Context, tool model.Tool, req *mcp.CallToolRequest) error {
	if !g.EnterpriseCfg.Enabled {
		return nil
	}
	p, _ := enterprise.PrincipalFromContext(ctx)
	inv, ok := enterprise.InvocationFromContext(ctx)
	canonical, _ := enterprise.CanonicalizeJSON(req.Params.Arguments)
	if !ok || !p.CompleteDataIdentity() || inv.GatewayToolName != tool.GatewayName || inv.ToolRevision != toolFingerprint(tool) || string(canonical) != string(inv.CanonicalArgs) {
		return ErrForbidden
	}
	return g.DispatchInvocation(ctx, p, inv)
}

func (g *Gateway) discoveryAudit(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		res, err := next(ctx, method, req)
		inv, _ := enterprise.InvocationFromContext(ctx)
		if method == "tools/list" || method == "tools/call" && (inv.GatewayToolName == "search_tools" || inv.GatewayToolName == "describe_tool") {
			p, _ := enterprise.PrincipalFromContext(ctx)
			d := enterprise.ToolDecision{Allowed: err == nil, ReasonCode: "DISCOVERY"}
			if err != nil {
				d.ReasonCode = "DISCOVERY_DENIED"
			}
			if e := g.RecordDecision(ctx, p, inv, d); e != nil {
				return nil, &jsonrpc.Error{Code: -32603, Message: "Audit unavailable"}
			}
		}
		return res, err
	}
}

// A cached SDK server can outlive a sync. Do not advertise stale definitions
// or individually rescan every entry for every tool in a page.
func (g *Gateway) filterEnterpriseList(ctx context.Context, list *mcp.ListToolsResult, index map[string]model.Tool, searchMode bool) (mcp.Result, error) {
	p, ok := enterprise.PrincipalFromContext(ctx)
	if !ok || !p.CompleteDataIdentity() {
		return nil, ErrUnauthorized
	}
	eps, _, err := g.EnterpriseCatalog(ctx, p, p.Slug, false)
	if err != nil {
		return nil, ErrForbidden
	}
	allowed := map[string]bool{}
	for _, ep := range eps {
		for _, row := range ep.Tools {
			if meta, ok := index[row.GatewayName]; ok && toolFingerprint(meta) == row.ToolRevision {
				allowed[row.GatewayName] = true
			}
		}
	}
	result := *list
	result.Tools = []*mcp.Tool{}
	for _, t := range list.Tools {
		if allowed[t.Name] || searchMode && len(allowed) > 0 && (t.Name == "search_tools" || t.Name == "describe_tool" || t.Name == "execute_tool") {
			result.Tools = append(result.Tools, t)
		}
	}
	return &result, nil
}
