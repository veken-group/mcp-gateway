package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/security"
	"gorm.io/gorm"
)

const (
	ExtensionUI     = "io.modelcontextprotocol/ui"
	ExtensionSkills = "io.modelcontextprotocol/skills"
	ExtensionTasks  = "io.modelcontextprotocol/tasks"
)

// EncodeGatewayURI prefixes upstream resource URIs with the owning server namespace.
func EncodeGatewayURI(namespace, rawURI string) string {
	rawURI = strings.TrimSpace(rawURI)
	if rawURI == "" || namespace == "" {
		return rawURI
	}
	switch {
	case strings.HasPrefix(rawURI, "ui://"):
		return "ui://" + namespace + "/" + strings.TrimPrefix(rawURI, "ui://")
	case strings.HasPrefix(rawURI, "skill://"):
		return "skill://" + namespace + "/" + strings.TrimPrefix(rawURI, "skill://")
	default:
		return "gw://" + namespace + "/" + rawURI
	}
}

// DecodeGatewayURI extracts namespace and upstream resource URI from a gateway URI.
func DecodeGatewayURI(gatewayURI string) (namespace, upstreamURI string, ok bool) {
	switch {
	case strings.HasPrefix(gatewayURI, "ui://"):
		rest := strings.TrimPrefix(gatewayURI, "ui://")
		ns, tail, found := strings.Cut(rest, "/")
		if !found || ns == "" || tail == "" {
			return "", "", false
		}
		return ns, "ui://" + tail, true
	case strings.HasPrefix(gatewayURI, "skill://"):
		rest := strings.TrimPrefix(gatewayURI, "skill://")
		ns, tail, found := strings.Cut(rest, "/")
		if !found || ns == "" || tail == "" {
			return "", "", false
		}
		return ns, "skill://" + tail, true
	case strings.HasPrefix(gatewayURI, "gw://"):
		rest := strings.TrimPrefix(gatewayURI, "gw://")
		ns, tail, found := strings.Cut(rest, "/")
		if !found || ns == "" || tail == "" {
			return "", "", false
		}
		return ns, tail, true
	default:
		return "", "", false
	}
}

// RewriteToolAppsMeta rewrites ui:// resourceUri fields in tool _meta to namespace-prefixed gateway URIs.
func RewriteToolAppsMeta(namespace string, def *mcp.Tool) {
	if def == nil || len(def.Meta) == 0 || namespace == "" {
		return
	}
	meta := make(mcp.Meta, len(def.Meta))
	maps.Copy(meta, def.Meta)
	if rawUI, ok := meta["ui"].(map[string]any); ok {
		uiCopy := make(map[string]any, len(rawUI))
		maps.Copy(uiCopy, rawUI)
		if resURI, ok := uiCopy["resourceUri"].(string); ok && strings.HasPrefix(resURI, "ui://") {
			uiCopy["resourceUri"] = EncodeGatewayURI(namespace, resURI)
		}
		meta["ui"] = uiCopy
	}
	if legacyURI, ok := meta["ui/resourceUri"].(string); ok && strings.HasPrefix(legacyURI, "ui://") {
		meta["ui/resourceUri"] = EncodeGatewayURI(namespace, legacyURI)
	}
	def.Meta = meta
}

func decodeGatewaySymbol(gatewayName string) (namespace, upstreamName string, ok bool) {
	ns, raw, found := strings.Cut(gatewayName, "__")
	if !found || ns == "" || raw == "" {
		return "", "", false
	}
	if strings.HasPrefix(raw, "u_") {
		decoded, err := hex.DecodeString(strings.TrimPrefix(raw, "u_"))
		if err == nil && len(decoded) > 0 {
			return ns, string(decoded), true
		}
	}
	return ns, raw, true
}

func (g *Gateway) resolveScopeServers(ctx context.Context, scope string) (map[string]*model.Server, error) {
	resolved, err := g.resolveSearchScope(ctx, scope, true)
	if err != nil {
		return nil, err
	}
	principal, hasPrincipal := security.PrincipalFromContext(ctx)
	allServers, err := g.Repo.ListServers(ctx)
	if err != nil {
		return nil, err
	}
	allowedIDs := map[uint]bool{}
	if strings.HasPrefix(scope, "server:") {
		for _, s := range allServers {
			if fmt.Sprintf("server:%d", s.Id) == scope {
				allowedIDs[s.Id] = true
			}
		}
	} else if resolved.Virtual != nil {
		var sources []model.VirtualMCPSource
		if err := g.Repo.DB.WithContext(ctx).Where("virtual_mcp_id = ?", resolved.Virtual.Id).Find(&sources).Error; err != nil {
			return nil, err
		}
		for _, src := range sources {
			allowedIDs[src.ServerId] = true
		}
	}
	out := map[string]*model.Server{}
	for i := range allServers {
		srv := &allServers[i]
		if !srv.Enabled || srv.Namespace == nil || *srv.Namespace == "" {
			continue
		}
		if srv.TransportType == "openapi" {
			continue
		}
		if len(allowedIDs) > 0 && !allowedIDs[srv.Id] {
			continue
		}
		if hasPrincipal && principal.APIKey != nil && len(principal.APIKey.AllowedServerIds) > 0 {
			if !slices.Contains(principal.APIKey.AllowedServerIds, srv.Id) {
				continue
			}
		}
		out[*srv.Namespace] = srv
	}
	return out, nil
}

func isMethodNotFound(err error) bool {
	if err == nil {
		return false
	}
	var rpc *jsonrpc.Error
	if errors.As(err, &rpc) && rpc.Code == jsonrpc.CodeMethodNotFound {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "method not found") || strings.Contains(msg, "not implemented") || strings.Contains(msg, "unsupported")
}

func headersFromExtra(extra *mcp.RequestExtra) http.Header {
	if extra == nil {
		return nil
	}
	return extra.Header
}

func capabilitiesFromRequest(meta mcp.Meta, session *mcp.ServerSession) *mcp.ClientCapabilities {
	var raw *mcp.ClientCapabilities
	if meta != nil {
		if v, ok := meta[mcp.MetaKeyClientCapabilities]; ok && v != nil {
			if data, err := json.Marshal(v); err == nil {
				var parsed mcp.ClientCapabilities
				if json.Unmarshal(data, &parsed) == nil {
					raw = &parsed
				}
			}
		}
	}
	if raw == nil && session != nil {
		if initParams := session.InitializeParams(); initParams != nil {
			raw = initParams.Capabilities
		}
	}
	if raw == nil {
		return nil
	}
	out := &mcp.ClientCapabilities{Elicitation: raw.Elicitation}
	if len(raw.Extensions) > 0 {
		out.Extensions = maps.Clone(raw.Extensions)
	}
	return out
}

func (g *Gateway) buildEntryCapabilities() *mcp.ServerCapabilities {
	if g.EnterpriseCfg.Enabled {
		return &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}
	}
	caps := &mcp.ServerCapabilities{
		Tools:       &mcp.ToolCapabilities{},
		Resources:   &mcp.ResourceCapabilities{Subscribe: true},
		Prompts:     &mcp.PromptCapabilities{},
		Completions: &mcp.CompletionCapabilities{},
	}
	caps.AddExtension(ExtensionUI, map[string]any{"mimeTypes": []string{"text/html;profile=mcp-app"}})
	caps.AddExtension(ExtensionSkills, map[string]any{"version": model.ProtocolVersion})
	caps.AddExtension(ExtensionTasks, map[string]any{
		"list":   map[string]any{},
		"cancel": map[string]any{},
		"requests": map[string]any{
			"tools": map[string]any{"call": map[string]any{}},
		},
	})
	return caps
}

type subEntry struct {
	session *mcp.ClientSession
	cancel  context.CancelFunc
	refs    int
}

type entrySubscriptionHub struct {
	gateway *Gateway
	scope   string
	server  *mcp.Server
	mu      sync.Mutex
	subs    map[string]*subEntry
}

func (h *entrySubscriptionHub) subscribe(ctx context.Context, req *mcp.SubscribeRequest) error {
	ns, upstreamURI, ok := DecodeGatewayURI(req.Params.URI)
	if !ok {
		return mcp.ResourceNotFoundError(req.Params.URI)
	}
	servers, err := h.gateway.resolveScopeServers(ctx, h.scope)
	if err != nil {
		return err
	}
	srv, exists := servers[ns]
	if !exists {
		return mcp.ResourceNotFoundError(req.Params.URI)
	}
	key := ns + "\x00" + upstreamURI
	h.mu.Lock()
	if existing, ok := h.subs[key]; ok {
		existing.refs++
		h.mu.Unlock()
		return nil
	}
	h.mu.Unlock()

	subCtx, subCancel := context.WithCancel(context.Background())
	upSess, err := h.gateway.getPool().ConnectUncached(ctx, subCtx, srv, mcpclient.ConnectOptions{
		ForwardedHeaders: headersFromExtra(req.Extra),
		ResourceUpdatedHandler: func(cbCtx context.Context, n *mcp.ResourceUpdatedNotificationRequest) {
			if n == nil || n.Params == nil || h.server == nil {
				return
			}
			_ = h.server.ResourceUpdated(cbCtx, &mcp.ResourceUpdatedNotificationParams{
				URI: EncodeGatewayURI(ns, n.Params.URI),
			})
		},
	})
	if err != nil {
		subCancel()
		return err
	}
	if err := upSess.Subscribe(ctx, &mcp.SubscribeParams{URI: upstreamURI}); err != nil {
		_ = upSess.Close()
		subCancel()
		return err
	}
	h.mu.Lock()
	h.subs[key] = &subEntry{session: upSess, cancel: subCancel, refs: 1}
	h.mu.Unlock()
	return nil
}

func (h *entrySubscriptionHub) unsubscribe(ctx context.Context, req *mcp.UnsubscribeRequest) error {
	ns, upstreamURI, ok := DecodeGatewayURI(req.Params.URI)
	if !ok {
		return nil
	}
	key := ns + "\x00" + upstreamURI
	h.mu.Lock()
	entry, ok := h.subs[key]
	if !ok {
		h.mu.Unlock()
		return nil
	}
	entry.refs--
	if entry.refs > 0 {
		h.mu.Unlock()
		return nil
	}
	delete(h.subs, key)
	h.mu.Unlock()

	err := entry.session.Unsubscribe(ctx, &mcp.UnsubscribeParams{URI: upstreamURI})
	_ = entry.session.Close()
	entry.cancel()
	return err
}

func (g *Gateway) handleComplete(ctx context.Context, scope string, req *mcp.CompleteRequest) (*mcp.CompleteResult, error) {
	if req == nil || req.Params == nil || req.Params.Ref == nil {
		return &mcp.CompleteResult{}, nil
	}
	servers, err := g.resolveScopeServers(ctx, scope)
	if err != nil {
		return nil, err
	}
	var (
		ns     string
		newRef = *req.Params.Ref
		ok     bool
	)
	switch newRef.Type {
	case "ref/prompt":
		ns, newRef.Name, ok = decodeGatewaySymbol(newRef.Name)
	case "ref/resource":
		ns, newRef.URI, ok = DecodeGatewayURI(newRef.URI)
	default:
		return &mcp.CompleteResult{}, nil
	}
	if !ok {
		return &mcp.CompleteResult{}, nil
	}
	srv, exists := servers[ns]
	if !exists {
		return &mcp.CompleteResult{}, nil
	}
	sess, release, err := g.getPool().Acquire(ctx, srv, mcpclient.ConnectOptions{
		ForwardedHeaders:   headersFromExtra(req.Extra),
		ClientCapabilities: capabilitiesFromRequest(req.Params.Meta, req.Session),
	})
	if err != nil {
		return nil, err
	}
	healthy := false
	defer func() { release(healthy) }()
	res, err := sess.Complete(mcpclient.UpstreamContext(ctx), &mcp.CompleteParams{
		Ref:      &newRef,
		Argument: req.Params.Argument,
		Context:  req.Params.Context,
		Meta:     cloneForwardMeta(req.Params.Meta),
	})
	if err != nil {
		return nil, err
	}
	healthy = true
	return res, nil
}

func (g *Gateway) listResourcesAggregated(ctx context.Context, scope string, extra *mcp.RequestExtra) (*mcp.ListResourcesResult, error) {
	servers, err := g.resolveScopeServers(ctx, scope)
	if err != nil {
		return nil, err
	}
	type part struct {
		ns    string
		items []*mcp.Resource
	}
	ch := make(chan part, len(servers))
	var wg sync.WaitGroup
	for ns, srv := range servers {
		wg.Add(1)
		go func(ns string, srv *model.Server) {
			defer wg.Done()
			subCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			sess, release, err := g.getPool().Acquire(subCtx, srv, mcpclient.ConnectOptions{ForwardedHeaders: headersFromExtra(extra)})
			if err != nil {
				return
			}
			healthy := false
			defer func() { release(healthy) }()
			initRes := sess.InitializeResult()
			if initRes == nil || initRes.Capabilities == nil || initRes.Capabilities.Resources == nil {
				healthy = true
				return
			}
			var collected []*mcp.Resource
			cursor := ""
			for range 20 {
				res, err := sess.ListResources(mcpclient.UpstreamContext(subCtx), &mcp.ListResourcesParams{Cursor: cursor})
				if err != nil {
					if isMethodNotFound(err) {
						healthy = true
					}
					return
				}
				for _, r := range res.Resources {
					if r == nil {
						continue
					}
					cp := *r
					cp.URI = EncodeGatewayURI(ns, r.URI)
					collected = append(collected, &cp)
				}
				if res.NextCursor == "" || res.NextCursor == cursor {
					break
				}
				cursor = res.NextCursor
			}
			healthy = true
			ch <- part{ns: ns, items: collected}
		}(ns, srv)
	}
	wg.Wait()
	close(ch)
	out := &mcp.ListResourcesResult{Resources: []*mcp.Resource{}}
	for p := range ch {
		out.Resources = append(out.Resources, p.items...)
	}
	slices.SortFunc(out.Resources, func(a, b *mcp.Resource) int {
		return strings.Compare(a.URI, b.URI)
	})
	return out, nil
}

func (g *Gateway) listResourceTemplatesAggregated(ctx context.Context, scope string, extra *mcp.RequestExtra) (*mcp.ListResourceTemplatesResult, error) {
	servers, err := g.resolveScopeServers(ctx, scope)
	if err != nil {
		return nil, err
	}
	ch := make(chan []*mcp.ResourceTemplate, len(servers))
	var wg sync.WaitGroup
	for ns, srv := range servers {
		wg.Add(1)
		go func(ns string, srv *model.Server) {
			defer wg.Done()
			subCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			sess, release, err := g.getPool().Acquire(subCtx, srv, mcpclient.ConnectOptions{ForwardedHeaders: headersFromExtra(extra)})
			if err != nil {
				return
			}
			healthy := false
			defer func() { release(healthy) }()
			initRes := sess.InitializeResult()
			if initRes == nil || initRes.Capabilities == nil || initRes.Capabilities.Resources == nil {
				healthy = true
				return
			}
			var collected []*mcp.ResourceTemplate
			cursor := ""
			for range 20 {
				res, err := sess.ListResourceTemplates(mcpclient.UpstreamContext(subCtx), &mcp.ListResourceTemplatesParams{Cursor: cursor})
				if err != nil {
					if isMethodNotFound(err) {
						healthy = true
					}
					return
				}
				for _, rt := range res.ResourceTemplates {
					if rt == nil {
						continue
					}
					cp := *rt
					cp.URITemplate = EncodeGatewayURI(ns, rt.URITemplate)
					collected = append(collected, &cp)
				}
				if res.NextCursor == "" || res.NextCursor == cursor {
					break
				}
				cursor = res.NextCursor
			}
			healthy = true
			ch <- collected
		}(ns, srv)
	}
	wg.Wait()
	close(ch)
	out := &mcp.ListResourceTemplatesResult{ResourceTemplates: []*mcp.ResourceTemplate{}}
	for items := range ch {
		out.ResourceTemplates = append(out.ResourceTemplates, items...)
	}
	slices.SortFunc(out.ResourceTemplates, func(a, b *mcp.ResourceTemplate) int {
		return strings.Compare(a.URITemplate, b.URITemplate)
	})
	return out, nil
}

func (g *Gateway) readResourceRouted(ctx context.Context, scope string, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	if req == nil || req.Params == nil {
		return nil, mcp.ResourceNotFoundError("")
	}
	ns, upstreamURI, ok := DecodeGatewayURI(req.Params.URI)
	if !ok {
		return nil, mcp.ResourceNotFoundError(req.Params.URI)
	}
	servers, err := g.resolveScopeServers(ctx, scope)
	if err != nil {
		return nil, err
	}
	srv, exists := servers[ns]
	if !exists {
		return nil, mcp.ResourceNotFoundError(req.Params.URI)
	}
	sess, release, err := g.acquireSessionWithProgress(ctx, ctx, srv, headersFromExtra(req.Extra), req.Params.Meta, req.Session, req.Params.GetProgressToken())
	if err != nil {
		return nil, err
	}
	healthy := false
	defer func() { release(healthy) }()

	res, err := sess.ReadResource(mcpclient.UpstreamContext(ctx), &mcp.ReadResourceParams{
		URI:            upstreamURI,
		Meta:           cloneForwardMeta(req.Params.Meta),
		InputResponses: req.Params.InputResponses,
		RequestState:   req.Params.RequestState,
	})
	if err != nil {
		return nil, err
	}
	healthy = true
	cp := *res
	cp.Contents = make([]*mcp.ResourceContents, len(res.Contents))
	for i, c := range res.Contents {
		if c == nil {
			continue
		}
		item := *c
		if item.URI == "" {
			item.URI = req.Params.URI
		} else {
			item.URI = EncodeGatewayURI(ns, item.URI)
		}
		cp.Contents[i] = &item
	}
	return &cp, nil
}

func (g *Gateway) listPromptsAggregated(ctx context.Context, scope string, extra *mcp.RequestExtra) (*mcp.ListPromptsResult, error) {
	servers, err := g.resolveScopeServers(ctx, scope)
	if err != nil {
		return nil, err
	}
	ch := make(chan []*mcp.Prompt, len(servers))
	var wg sync.WaitGroup
	for ns, srv := range servers {
		wg.Add(1)
		go func(ns string, srv *model.Server) {
			defer wg.Done()
			subCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			sess, release, err := g.getPool().Acquire(subCtx, srv, mcpclient.ConnectOptions{ForwardedHeaders: headersFromExtra(extra)})
			if err != nil {
				return
			}
			healthy := false
			defer func() { release(healthy) }()
			initRes := sess.InitializeResult()
			if initRes == nil || initRes.Capabilities == nil || initRes.Capabilities.Prompts == nil {
				healthy = true
				return
			}
			var collected []*mcp.Prompt
			cursor := ""
			for range 20 {
				res, err := sess.ListPrompts(mcpclient.UpstreamContext(subCtx), &mcp.ListPromptsParams{Cursor: cursor})
				if err != nil {
					if isMethodNotFound(err) {
						healthy = true
					}
					return
				}
				for _, p := range res.Prompts {
					if p == nil {
						continue
					}
					cp := *p
					cp.Name = model.GatewayName(ns, p.Name)
					collected = append(collected, &cp)
				}
				if res.NextCursor == "" || res.NextCursor == cursor {
					break
				}
				cursor = res.NextCursor
			}
			healthy = true
			ch <- collected
		}(ns, srv)
	}
	wg.Wait()
	close(ch)
	out := &mcp.ListPromptsResult{Prompts: []*mcp.Prompt{}}
	for items := range ch {
		out.Prompts = append(out.Prompts, items...)
	}
	slices.SortFunc(out.Prompts, func(a, b *mcp.Prompt) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (g *Gateway) getPromptRouted(ctx context.Context, scope string, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	if req == nil || req.Params == nil {
		return nil, ValidationError{"提示词名称不能为空"}
	}
	ns, upstreamName, ok := decodeGatewaySymbol(req.Params.Name)
	if !ok {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "无效的提示词名称: " + req.Params.Name}
	}
	servers, err := g.resolveScopeServers(ctx, scope)
	if err != nil {
		return nil, err
	}
	srv, exists := servers[ns]
	if !exists {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "提示词所在服务不可用或无权访问"}
	}
	sess, release, err := g.acquireSessionWithProgress(ctx, ctx, srv, headersFromExtra(req.Extra), req.Params.Meta, req.Session, req.Params.GetProgressToken())
	if err != nil {
		return nil, err
	}
	healthy := false
	defer func() { release(healthy) }()

	res, err := sess.GetPrompt(mcpclient.UpstreamContext(ctx), &mcp.GetPromptParams{
		Name:           upstreamName,
		Arguments:      req.Params.Arguments,
		Meta:           cloneForwardMeta(req.Params.Meta),
		InputResponses: req.Params.InputResponses,
		RequestState:   req.Params.RequestState,
	})
	if err != nil {
		return nil, err
	}
	healthy = true
	return res, nil
}

func (g *Gateway) acquireSessionWithProgress(connectCtx, notifyCtx context.Context, srv *model.Server, forwarded http.Header, meta mcp.Meta, downstream *mcp.ServerSession, progressToken any) (*mcp.ClientSession, func(bool), error) {
	return g.acquireSessionWithEnterprise(connectCtx, notifyCtx, srv, forwarded, nil, false, meta, downstream, progressToken)
}

func (g *Gateway) acquireSessionWithEnterprise(connectCtx, notifyCtx context.Context, srv *model.Server, forwarded http.Header, enterpriseHeaders http.Header, disablePooling bool, meta mcp.Meta, downstream *mcp.ServerSession, progressToken any) (*mcp.ClientSession, func(bool), error) {
	opts := mcpclient.ConnectOptions{
		ForwardedHeaders:      forwarded,
		EnterpriseHeaders:     enterpriseHeaders,
		DisablePooling:        disablePooling,
		ClientCapabilities:    capabilitiesFromRequest(meta, downstream),
		DisableMultiRoundTrip: true,
	}
	if progressToken != nil && downstream != nil {
		if notifyCtx == nil {
			notifyCtx = connectCtx
		}
		opts.ProgressHandler = func(_ context.Context, n *mcp.ProgressNotificationClientRequest) {
			if n == nil || n.Params == nil {
				return
			}
			_ = downstream.NotifyProgress(notifyCtx, &mcp.ProgressNotificationParams{
				ProgressToken: progressToken,
				Progress:      n.Params.Progress,
				Total:         n.Params.Total,
				Message:       n.Params.Message,
			})
		}
		sess, err := g.getPool().ConnectUncached(connectCtx, context.Background(), srv, opts)
		if err != nil {
			return nil, func(bool) {}, err
		}
		return sess, func(bool) { _ = sess.Close() }, nil
	}
	return g.getPool().Acquire(connectCtx, srv, opts)
}

func (g *Gateway) newSubscriptionHub(scope string) *entrySubscriptionHub {
	return &entrySubscriptionHub{
		gateway: g,
		scope:   scope,
		subs:    map[string]*subEntry{},
	}
}

func (g *Gateway) registerExtensions(server *mcp.Server, scope string, toolIndex map[string]model.Tool, searchMode bool) {
	if !g.EnterpriseCfg.Enabled {
		// Custom methods for Skills (#8) and Tasks (#10).
		_ = mcp.AddReceivingCustomMethod(server, "skills/list", func(ctx context.Context, ss *mcp.ServerSession, params *mcpclient.SkillsListParams) (*mcpclient.SkillsListResult, error) {
			return g.listSkillsAggregated(ctx, scope)
		})
		_ = mcp.AddReceivingCustomMethod(server, "skills/get", func(ctx context.Context, ss *mcp.ServerSession, params *mcpclient.SkillsGetParams) (*mcpclient.SkillsGetResult, error) {
			return g.getSkillRouted(ctx, scope, params)
		})
		_ = mcp.AddReceivingCustomMethod(server, "tasks/get", func(ctx context.Context, ss *mcp.ServerSession, params *mcpclient.TaskGetParams) (*mcpclient.TaskInfo, error) {
			return g.getTaskRouted(ctx, scope, params)
		})
		_ = mcp.AddReceivingCustomMethod(server, "tasks/list", func(ctx context.Context, ss *mcp.ServerSession, params *mcpclient.TaskListParams) (*mcpclient.TaskListResult, error) {
			return g.listTasksScoped(ctx, scope, params)
		})
		_ = mcp.AddReceivingCustomMethod(server, "tasks/result", func(ctx context.Context, ss *mcp.ServerSession, params *mcpclient.TaskResultParams) (*mcpclient.TaskResultResponse, error) {
			return g.getTaskResultRouted(ctx, scope, params)
		})
		_ = mcp.AddReceivingCustomMethod(server, "tasks/cancel", func(ctx context.Context, ss *mcp.ServerSession, params *mcpclient.TaskCancelParams) (*mcpclient.TaskInfo, error) {
			return g.cancelTaskRouted(ctx, scope, params)
		})

	}
	// Middleware registration order (last registered runs outermost first):
	// 1. Extension & authz filtering middleware
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if g.EnterpriseCfg.Enabled && enterprise.UngovernedMethod(method) {
				return nil, &jsonrpc.Error{Code: -32601, Message: "method disabled"}
			}
			extra := req.GetExtra()
			switch method {
			case "resources/list":
				return g.listResourcesAggregated(ctx, scope, extra)
			case "resources/templates/list":
				return g.listResourceTemplatesAggregated(ctx, scope, extra)
			case "resources/read":
				readReq, ok := req.(*mcp.ReadResourceRequest)
				if !ok {
					return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "无效的 resources/read 请求"}
				}
				return g.readResourceRouted(ctx, scope, readReq)
			case "prompts/list":
				return g.listPromptsAggregated(ctx, scope, extra)
			case "prompts/get":
				promptReq, ok := req.(*mcp.GetPromptRequest)
				if !ok {
					return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "无效的 prompts/get 请求"}
				}
				return g.getPromptRouted(ctx, scope, promptReq)
			}

			res, err := next(ctx, method, req)
			if err != nil || method != "tools/list" {
				return res, err
			}
			list, ok := res.(*mcp.ListToolsResult)
			if !ok || list == nil || len(list.Tools) == 0 {
				return res, err
			}
			if g.EnterpriseCfg.Enabled {
				return g.filterEnterpriseList(ctx, list, toolIndex, searchMode)
			}
			// Search handlers are generated locally. Advertise them only when the
			// current caller can discover at least one real tool in this entry.
			visibleSearch := false
			if searchMode {
				for _, meta := range toolIndex {
					ns, _, _ := strings.Cut(meta.GatewayName, "__")
					if g.AuthorizeTool(ctx, scope, meta.ServerId, ns, meta.GatewayName, meta.Name, parseToolAnnotations(meta.Definition), "list") == nil {
						visibleSearch = true
						break
					}
				}
			}
			filtered := make([]*mcp.Tool, 0, len(list.Tools))
			for _, t := range list.Tools {
				meta, found := toolIndex[t.Name]
				if !found {
					if visibleSearch && (t.Name == "search_tools" || t.Name == "describe_tool" || t.Name == "execute_tool") {
						filtered = append(filtered, t)
					}
					continue
				}
				ns, _, _ := strings.Cut(meta.GatewayName, "__")
				if g.AuthorizeTool(ctx, scope, meta.ServerId, ns, meta.GatewayName, meta.Name, t.Annotations, "list") == nil {
					filtered = append(filtered, t)
				}
			}
			copied := *list
			copied.Tools = filtered
			return &copied, nil
		}
	})
	// 2. Call observation middleware
	server.AddReceivingMiddleware(g.Calls.Middleware)
	// 3. Outermost scope context middleware
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			return next(WithEntryScope(ctx, scope), method, req)
		}
	})
}

func (g *Gateway) listSkillsAggregated(ctx context.Context, scope string) (*mcpclient.SkillsListResult, error) {
	servers, err := g.resolveScopeServers(ctx, scope)
	if err != nil {
		return nil, err
	}
	ch := make(chan []mcpclient.SkillSummary, len(servers))
	var wg sync.WaitGroup
	for ns, srv := range servers {
		wg.Add(1)
		go func(ns string, srv *model.Server) {
			defer wg.Done()
			subCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			sess, release, err := g.getPool().Acquire(subCtx, srv, mcpclient.ConnectOptions{})
			if err != nil {
				return
			}
			healthy := false
			defer func() { release(healthy) }()
			res, err := mcp.CallCustomMethod[*mcpclient.SkillsListParams, *mcpclient.SkillsListResult](
				mcpclient.UpstreamContext(subCtx), sess, "skills/list", &mcpclient.SkillsListParams{},
			)
			if err != nil {
				if isMethodNotFound(err) {
					healthy = true
				}
				return
			}
			items := make([]mcpclient.SkillSummary, 0, len(res.Skills))
			for _, s := range res.Skills {
				cp := s
				cp.Name = model.GatewayName(ns, s.Name)
				if s.URI != "" {
					cp.URI = EncodeGatewayURI(ns, s.URI)
				}
				items = append(items, cp)
			}
			healthy = true
			ch <- items
		}(ns, srv)
	}
	wg.Wait()
	close(ch)
	out := &mcpclient.SkillsListResult{Skills: []mcpclient.SkillSummary{}}
	for items := range ch {
		out.Skills = append(out.Skills, items...)
	}
	slices.SortFunc(out.Skills, func(a, b mcpclient.SkillSummary) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (g *Gateway) getSkillRouted(ctx context.Context, scope string, params *mcpclient.SkillsGetParams) (*mcpclient.SkillsGetResult, error) {
	if params == nil {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "skills/get 参数不能为空"}
	}
	var (
		ns           string
		upstreamName string
		upstreamURI  string
		ok           bool
	)
	if params.URI != "" {
		ns, upstreamURI, ok = DecodeGatewayURI(params.URI)
	} else if params.Name != "" {
		ns, upstreamName, ok = decodeGatewaySymbol(params.Name)
	}
	if !ok {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "无效的 Skill 名称或 URI"}
	}
	servers, err := g.resolveScopeServers(ctx, scope)
	if err != nil {
		return nil, err
	}
	srv, exists := servers[ns]
	if !exists {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Skill 所在服务不可用或无权访问"}
	}
	sess, release, err := g.getPool().Acquire(ctx, srv, mcpclient.ConnectOptions{})
	if err != nil {
		return nil, err
	}
	healthy := false
	defer func() { release(healthy) }()

	res, err := mcp.CallCustomMethod[*mcpclient.SkillsGetParams, *mcpclient.SkillsGetResult](
		mcpclient.UpstreamContext(ctx), sess, "skills/get", &mcpclient.SkillsGetParams{
			Name: upstreamName,
			URI:  upstreamURI,
		},
	)
	if err != nil {
		return nil, err
	}
	healthy = true
	cp := *res
	if cp.Name != "" {
		cp.Name = model.GatewayName(ns, cp.Name)
	}
	if cp.URI != "" {
		cp.URI = EncodeGatewayURI(ns, cp.URI)
	}
	if len(cp.Files) > 0 {
		files := make([]mcpclient.SkillFile, len(cp.Files))
		for i, f := range cp.Files {
			files[i] = f
			if files[i].URI != "" {
				files[i].URI = EncodeGatewayURI(ns, files[i].URI)
			}
		}
		cp.Files = files
	}
	return &cp, nil
}

func (g *Gateway) maybeRecordTaskResult(ctx context.Context, scope string, server *model.Server, tool model.Tool, reqMeta mcp.Meta, result *mcp.CallToolResult) {
	if result == nil || server == nil || server.Namespace == nil {
		return
	}
	upstreamTaskID, status, statusMsg, ttlMs, pollMs, hasTask := extractTaskHandle(result.Meta)
	taskRequested := reqMeta != nil && (reqMeta[ExtensionTasks] != nil || reqMeta["task"] != nil)
	if !hasTask && !taskRequested {
		return
	}
	if status == "" {
		if result.NeedsInput() {
			status = "input_required"
		} else if result.IsError {
			status = "failed"
		} else if hasTask {
			status = "working"
		} else {
			status = "completed"
		}
	}
	gatewayTaskID := "tsk_" + rand.Text()
	principalSub, ownerErr := repo.TaskOwner(ctx)
	if g.EnterpriseCfg.Enabled || ownerErr != nil {
		delete(result.Meta, ExtensionTasks)
		delete(result.Meta, "io.modelcontextprotocol/related-task")
		delete(result.Meta, "task")
		return
	}
	var resultJSON string
	if !hasTask {
		if b, err := json.Marshal(result); err == nil {
			resultJSON = string(b)
		}
	}
	taskRow := &model.MCPTask{
		TaskID:           gatewayTaskID,
		Scope:            scope,
		ServerId:         server.Id,
		Namespace:        *server.Namespace,
		ToolName:         tool.GatewayName,
		UpstreamTaskID:   upstreamTaskID,
		PrincipalSubject: principalSub,
		Status:           status,
		StatusMessage:    statusMsg,
		TTLMs:            ttlMs,
		PollIntervalMs:   pollMs,
		ResultJSON:       resultJSON,
	}
	if err := g.Repo.CreateTask(ctx, taskRow); err != nil {
		return
	}
	meta := mcp.Meta{}
	if result.Meta != nil {
		maps.Copy(meta, result.Meta)
	}
	rewriteTaskMetaField(meta, "io.modelcontextprotocol/related-task", gatewayTaskID)
	rewriteTaskMetaField(meta, "task", gatewayTaskID)
	rewriteTaskMetaField(meta, ExtensionTasks, gatewayTaskID)
	if !hasTask {
		meta[ExtensionTasks] = map[string]any{"taskId": gatewayTaskID, "status": status}
	}
	result.Meta = meta
}

func extractTaskHandle(meta mcp.Meta) (upstreamID, status, statusMsg string, ttl, poll int64, ok bool) {
	if meta == nil {
		return "", "", "", 0, 0, false
	}
	for _, key := range []string{"io.modelcontextprotocol/related-task", "task", ExtensionTasks} {
		raw, exists := meta[key]
		if !exists || raw == nil {
			continue
		}
		if s, isStr := raw.(string); isStr && s != "" {
			return s, "", "", 0, 0, true
		}
		b, err := json.Marshal(raw)
		if err != nil {
			continue
		}
		var parsed struct {
			TaskID        string `json:"taskId"`
			Status        string `json:"status"`
			StatusMessage string `json:"statusMessage"`
			TTL           int64  `json:"ttl"`
			PollInterval  int64  `json:"pollInterval"`
		}
		if json.Unmarshal(b, &parsed) == nil && parsed.TaskID != "" {
			return parsed.TaskID, parsed.Status, parsed.StatusMessage, parsed.TTL, parsed.PollInterval, true
		}
	}
	return "", "", "", 0, 0, false
}

func rewriteTaskMetaField(meta mcp.Meta, key, gatewayTaskID string) {
	raw, exists := meta[key]
	if !exists || raw == nil {
		return
	}
	if _, isStr := raw.(string); isStr {
		meta[key] = gatewayTaskID
		return
	}
	if m, isMap := raw.(map[string]any); isMap {
		cp := make(map[string]any, len(m))
		maps.Copy(cp, m)
		if _, hasID := cp["taskId"]; hasID {
			cp["taskId"] = gatewayTaskID
		}
		meta[key] = cp
	}
}

func (g *Gateway) authorizeTask(ctx context.Context, scope, taskID string) (*model.MCPTask, error) {
	task, err := g.Repo.TaskByID(ctx, taskID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "任务不存在: " + taskID}
	}
	if err != nil {
		return nil, err
	}
	if scope != "" && task.Scope != scope {
		return nil, &jsonrpc.Error{Code: -32003, Message: "无权访问其他入口的任务"}
	}
	return task, nil
}

func (g *Gateway) getTaskRouted(ctx context.Context, scope string, params *mcpclient.TaskGetParams) (*mcpclient.TaskInfo, error) {
	if params == nil || params.TaskID == "" {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "taskId 不能为空"}
	}
	task, err := g.authorizeTask(ctx, scope, params.TaskID)
	if err != nil {
		return nil, err
	}
	if task.UpstreamTaskID == "" {
		return &mcpclient.TaskInfo{
			TaskID:        task.TaskID,
			Status:        task.Status,
			StatusMessage: task.StatusMessage,
			TTL:           task.TTLMs,
			PollInterval:  task.PollIntervalMs,
			Namespace:     task.Namespace,
			ToolName:      task.ToolName,
		}, nil
	}
	srv, err := g.Repo.Server(ctx, task.ServerId)
	if err != nil {
		return nil, err
	}
	sess, release, err := g.getPool().Acquire(ctx, srv, mcpclient.ConnectOptions{})
	if err != nil {
		return nil, err
	}
	healthy := false
	defer func() { release(healthy) }()
	res, err := mcp.CallCustomMethod[*mcpclient.TaskGetParams, *mcpclient.TaskInfo](
		mcpclient.UpstreamContext(ctx), sess, "tasks/get", &mcpclient.TaskGetParams{TaskID: task.UpstreamTaskID},
	)
	if err != nil {
		return nil, err
	}
	healthy = true
	updates := map[string]any{}
	if res.Status != "" {
		updates["status"] = res.Status
	}
	if res.StatusMessage != "" {
		updates["status_message"] = res.StatusMessage
	}
	if len(updates) > 0 {
		_ = g.Repo.UpdateTask(ctx, task.TaskID, updates)
	}
	cp := *res
	cp.TaskID = task.TaskID
	cp.Namespace = task.Namespace
	cp.ToolName = task.ToolName
	return &cp, nil
}

func (g *Gateway) listTasksScoped(ctx context.Context, scope string, _ *mcpclient.TaskListParams) (*mcpclient.TaskListResult, error) {
	principalSub, ownerErr := repo.TaskOwner(ctx)
	if ownerErr != nil {
		return nil, ownerErr
	}
	rows, err := g.Repo.ListTasks(ctx, scope, principalSub, 100)
	if err != nil {
		return nil, err
	}
	items := make([]mcpclient.TaskInfo, 0, len(rows))
	for _, r := range rows {
		items = append(items, mcpclient.TaskInfo{
			TaskID:        r.TaskID,
			Status:        r.Status,
			StatusMessage: r.StatusMessage,
			CreatedAt:     r.CreatedAt.UTC().Format(time.RFC3339),
			LastUpdatedAt: r.UpdatedAt.UTC().Format(time.RFC3339),
			TTL:           r.TTLMs,
			PollInterval:  r.PollIntervalMs,
			Namespace:     r.Namespace,
			ToolName:      r.ToolName,
		})
	}
	return &mcpclient.TaskListResult{Tasks: items}, nil
}

func (g *Gateway) getTaskResultRouted(ctx context.Context, scope string, params *mcpclient.TaskResultParams) (*mcpclient.TaskResultResponse, error) {
	if params == nil || params.TaskID == "" {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "taskId 不能为空"}
	}
	task, err := g.authorizeTask(ctx, scope, params.TaskID)
	if err != nil {
		return nil, err
	}
	if task.UpstreamTaskID == "" && task.ResultJSON != "" {
		return &mcpclient.TaskResultResponse{
			TaskID: task.TaskID,
			Status: task.Status,
			Result: json.RawMessage(task.ResultJSON),
		}, nil
	}
	srv, err := g.Repo.Server(ctx, task.ServerId)
	if err != nil {
		return nil, err
	}
	sess, release, err := g.getPool().Acquire(ctx, srv, mcpclient.ConnectOptions{})
	if err != nil {
		return nil, err
	}
	healthy := false
	defer func() { release(healthy) }()
	res, err := mcp.CallCustomMethod[*mcpclient.TaskResultParams, *mcpclient.TaskResultResponse](
		mcpclient.UpstreamContext(ctx), sess, "tasks/result", &mcpclient.TaskResultParams{TaskID: task.UpstreamTaskID},
	)
	if err != nil {
		return nil, err
	}
	healthy = true
	cp := *res
	cp.TaskID = task.TaskID
	if cp.Status == "" {
		cp.Status = "completed"
	}
	if b, err := json.Marshal(&cp); err == nil {
		_ = g.Repo.UpdateTask(ctx, task.TaskID, map[string]any{"status": cp.Status, "result_json": string(b)})
	}
	return &cp, nil
}

func (g *Gateway) cancelTaskRouted(ctx context.Context, scope string, params *mcpclient.TaskCancelParams) (*mcpclient.TaskInfo, error) {
	if params == nil || params.TaskID == "" {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "taskId 不能为空"}
	}
	task, err := g.authorizeTask(ctx, scope, params.TaskID)
	if err != nil {
		return nil, err
	}
	var out *mcpclient.TaskInfo
	if task.UpstreamTaskID != "" {
		srv, err := g.Repo.Server(ctx, task.ServerId)
		if err != nil {
			return nil, err
		}
		sess, release, err := g.getPool().Acquire(ctx, srv, mcpclient.ConnectOptions{})
		if err != nil {
			return nil, err
		}
		healthy := false
		res, callErr := mcp.CallCustomMethod[*mcpclient.TaskCancelParams, *mcpclient.TaskInfo](
			mcpclient.UpstreamContext(ctx), sess, "tasks/cancel", &mcpclient.TaskCancelParams{TaskID: task.UpstreamTaskID},
		)
		if callErr == nil {
			healthy = true
			out = res
		}
		release(healthy)
	}
	if err := g.Repo.UpdateTask(ctx, task.TaskID, map[string]any{"status": "cancelled"}); err != nil {
		return nil, err
	}
	if out == nil {
		out = &mcpclient.TaskInfo{
			TaskID:    task.TaskID,
			Status:    "cancelled",
			Namespace: task.Namespace,
			ToolName:  task.ToolName,
		}
	} else {
		out.TaskID = task.TaskID
		out.Status = "cancelled"
		out.Namespace = task.Namespace
		out.ToolName = task.ToolName
	}
	return out, nil
}

// CancelTaskByID cancels a task from the admin management UI.
func (g *Gateway) CancelTaskByID(ctx context.Context, taskID string) (*mcpclient.TaskInfo, error) {
	return g.cancelTaskRouted(ctx, "", &mcpclient.TaskCancelParams{TaskID: taskID})
}
