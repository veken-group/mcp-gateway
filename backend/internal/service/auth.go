package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"github.com/veken/veken-mcp-gateway/internal/security"
	"gorm.io/gorm"
)

var (
	ErrUnauthorized = errors.New("未认证或凭据无效")
	ErrForbidden    = errors.New("无权访问该 MCP 资源")
)

type entryScopeKey struct{}

func WithEntryScope(ctx context.Context, scope string) context.Context {
	return context.WithValue(ctx, entryScopeKey{}, scope)
}

func EntryScopeFromContext(ctx context.Context) string {
	if scope, ok := ctx.Value(entryScopeKey{}).(string); ok && scope != "" {
		return scope
	}
	if info, ok := observation.VirtualMCPFromContext(ctx); ok && info.Id > 0 {
		return "virtual:" + stringUint(info.Id)
	}
	return "global"
}

func stringUint(v uint) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func (s *Gateway) getPolicyEngine() *security.PolicyEngine {
	s.policyEngineOnce.Do(func() {
		s.policyEngine = security.NewPolicyEngine()
	})
	return s.policyEngine
}

func (s *Gateway) getJWKSVerifier() *security.JWKSVerifier {
	s.jwksOnce.Do(func() {
		if strings.TrimSpace(s.AuthCfg.JWKSURL) == "" {
			return
		}
		var audiences []string
		if s.AuthCfg.Audience != "" {
			audiences = append(audiences, s.AuthCfg.Audience)
		}
		if s.AuthCfg.ResourceURL != "" && s.AuthCfg.ResourceURL != s.AuthCfg.Audience {
			audiences = append(audiences, s.AuthCfg.ResourceURL)
		}
		s.jwksVerifier = security.NewJWKSVerifier(s.AuthCfg.JWKSURL, s.AuthCfg.Issuer, audiences, nil)
	})
	return s.jwksVerifier
}

func (s *Gateway) SetJWKSVerifierForTest(verifier *security.JWKSVerifier) {
	s.getJWKSVerifier()
	s.jwksVerifier = verifier
}

func (s *Gateway) SetAuthConfig(cfg infra.AuthCfg) {
	s.AuthCfg = cfg
	s.jwksVerifier = nil
	if strings.TrimSpace(cfg.JWKSURL) != "" {
		var audiences []string
		if cfg.Audience != "" {
			audiences = append(audiences, cfg.Audience)
		}
		if cfg.ResourceURL != "" && cfg.ResourceURL != cfg.Audience {
			audiences = append(audiences, cfg.ResourceURL)
		}
		s.jwksVerifier = security.NewJWKSVerifier(cfg.JWKSURL, cfg.Issuer, audiences, nil)
	}
}

func (s *Gateway) invalidatePolicyCache() {
	s.policyEpoch.Add(1)
	s.policyCacheMu.Lock()
	s.cachedPolicies = nil
	s.policyCacheMu.Unlock()
}

func (s *Gateway) enabledAccessPolicies(ctx context.Context) ([]model.AccessPolicy, error) {
	epoch := s.policyEpoch.Load()
	s.policyCacheMu.RLock()
	if s.cachedPolicies != nil && s.cachedPolicyEpoch == epoch {
		out := s.cachedPolicies
		s.policyCacheMu.RUnlock()
		return out, nil
	}
	s.policyCacheMu.RUnlock()

	items, err := s.Repo.ListEnabledAccessPolicies(ctx)
	if err != nil {
		return nil, err
	}
	s.policyCacheMu.Lock()
	if s.policyEpoch.Load() == epoch {
		s.cachedPolicies = items
		s.cachedPolicyEpoch = epoch
	}
	s.policyCacheMu.Unlock()
	return items, nil
}

func extractBearerOrAPIKey(r *http.Request) (raw string, explicit bool) {
	if r == nil {
		return "", false
	}
	if key := strings.TrimSpace(r.Header.Get("X-API-Key")); key != "" {
		return key, true
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		tok := strings.TrimSpace(auth[7:])
		if tok != "" {
			return tok, true
		}
	}
	return "", false
}

func (s *Gateway) AuthenticateRequest(ctx context.Context, r *http.Request) (*security.Principal, error) {
	token, present := extractBearerOrAPIKey(r)
	if !present {
		if s.AuthCfg.Enabled && !s.AuthCfg.AllowAnonymous {
			return nil, ErrUnauthorized
		}
		return &security.Principal{Kind: "anonymous"}, nil
	}

	if strings.HasPrefix(token, "vkn_") {
		key, err := s.Repo.FindAPIKeyByHash(ctx, security.HashAPIKey(token))
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrUnauthorized
		}
		if err != nil {
			return nil, err
		}
		if !key.Enabled {
			return nil, ErrUnauthorized
		}
		if key.ExpiresAt != nil && key.ExpiresAt.Before(time.Now().UTC()) {
			return nil, ErrUnauthorized
		}
		_ = s.Repo.TouchAPIKeyLastUsed(ctx, key.Id)
		return &security.Principal{
			Kind:    "api_key",
			Subject: key.KeyPrefix,
			Name:    key.Name,
			Owner:   key.Owner,
			Team:    key.Team,
			Scopes:  key.AllowedScopes,
			Claims: map[string]any{
				"owner": key.Owner,
				"team":  key.Team,
			},
			APIKey: key,
		}, nil
	}

	verifier := s.getJWKSVerifier()
	if verifier == nil {
		return nil, ErrUnauthorized
	}
	return verifier.Verify(ctx, token)
}

func entryMetaFromContext(ctx context.Context, scope string) (entryType, entrySlug string) {
	switch {
	case strings.HasPrefix(scope, "virtual:"):
		entryType = "virtual"
		if info, ok := observation.VirtualMCPFromContext(ctx); ok {
			entrySlug = info.Slug
		}
	case strings.HasPrefix(scope, "server:"):
		entryType = "server"
	default:
		entryType = "unified"
	}
	return entryType, entrySlug
}

func (s *Gateway) AuthorizeTool(ctx context.Context, scope string, serverID uint, namespace, gatewayToolName, upstreamToolName string, annotations *mcp.ToolAnnotations, action string) error {
	if s.EnterpriseCfg.Enabled {
		p, ok := enterprise.PrincipalFromContext(ctx)
		if !ok || !p.CompleteDataIdentity() {
			return ErrUnauthorized
		}
		if s.EnterprisePolicies == nil {
			return ErrForbidden
		}
		inv, _ := enterprise.InvocationFromContext(ctx)
		if action == "list" {
			inv = enterprise.ToolInvocation{VirtualMCPSlug: p.Slug, GatewayToolName: gatewayToolName}
		}
		if inv.GatewayToolName != gatewayToolName || inv.VirtualMCPSlug != p.Slug {
			return ErrForbidden
		}
		d, err := s.EvaluateInvocation(ctx, p, inv)
		if err != nil || !visible(d) || action != "list" && ((!d.Allowed && inv.ApprovalID == "") || inv.PolicyVersion != d.PolicyVersion || inv.ToolRevision != d.ToolRevision) {
			return ErrForbidden
		}
		return nil
	}
	principal, _ := security.PrincipalFromContext(ctx)
	if principal != nil && principal.APIKey != nil {
		if !security.CheckAPIKeyAccess(principal.APIKey, scope, serverID, gatewayToolName) {
			return ErrForbidden
		}
	}

	policies, err := s.enabledAccessPolicies(ctx)
	if err != nil {
		return err
	}
	if len(policies) == 0 {
		return nil
	}
	entryType, entrySlug := entryMetaFromContext(ctx, scope)
	readOnly := annotations != nil && annotations.ReadOnlyHint
	destructive := annotations != nil && annotations.DestructiveHint != nil && *annotations.DestructiveHint

	allowed, reason, err := s.getPolicyEngine().Evaluate(policies, security.EvalInput{
		Principal:        principal,
		EntryScope:       scope,
		EntryType:        entryType,
		EntrySlug:        entrySlug,
		ToolName:         gatewayToolName,
		UpstreamToolName: upstreamToolName,
		Namespace:        namespace,
		ServerID:         serverID,
		ReadOnly:         readOnly,
		Destructive:      destructive,
		Action:           action,
	})
	if err != nil {
		return err
	}
	if !allowed {
		if reason != "" {
			return ValidationError{Message: reason}
		}
		return ErrForbidden
	}
	return nil
}

func parseToolAnnotations(defJSON string) *mcp.ToolAnnotations {
	if defJSON == "" {
		return nil
	}
	var def mcp.Tool
	if json.Unmarshal([]byte(defJSON), &def) != nil {
		return nil
	}
	return def.Annotations
}

// --- API Key & Access Policy CRUD ---

func normalizeStringSlice(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func normalizeUintSlice(in []uint) []uint {
	out := make([]uint, 0, len(in))
	seen := map[uint]bool{}
	for _, v := range in {
		if v == 0 || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func (s *Gateway) SaveAPIKey(ctx context.Context, id uint, in model.APIKeyInput) (*model.APIKeyCreateResult, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 100 {
		return nil, ValidationError{"密钥名称必填，且不能超过 100 字节"}
	}
	if in.RateLimitRPS < 0 || in.RateLimitRPS > 100000 {
		return nil, ValidationError{"每秒请求限制须在 0 至 100000 之间"}
	}
	if in.MaxConcurrent < 0 || in.MaxConcurrent > 10000 {
		return nil, ValidationError{"最大并发限制须在 0 至 10000 之间"}
	}
	scopes := normalizeStringSlice(in.AllowedScopes)
	serverIDs := normalizeUintSlice(in.AllowedServerIds)
	tools := normalizeStringSlice(in.AllowedTools)

	if id == 0 {
		plaintext, prefix, hash, err := security.GenerateAPIKey()
		if err != nil {
			return nil, err
		}
		enabled := true
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		record := model.APIKey{
			Name:             in.Name,
			KeyPrefix:        prefix,
			KeyHash:          hash,
			Owner:            strings.TrimSpace(in.Owner),
			Team:             strings.TrimSpace(in.Team),
			Description:      strings.TrimSpace(in.Description),
			Enabled:          enabled,
			ExpiresAt:        in.ExpiresAt,
			AllowedScopes:    scopes,
			AllowedServerIds: serverIDs,
			AllowedTools:     tools,
			RateLimitRPS:     in.RateLimitRPS,
			MaxConcurrent:    in.MaxConcurrent,
		}
		if err := s.Repo.DB.WithContext(ctx).Create(&record).Error; err != nil {
			return nil, err
		}
		return &model.APIKeyCreateResult{APIKey: record, SecretKey: plaintext}, nil
	}

	var existing model.APIKey
	if err := s.Repo.DB.WithContext(ctx).First(&existing, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if in.Version != nil && *in.Version != existing.GetVersion() {
		return nil, ConflictError{"密钥配置已变更，请刷新后重试"}
	}
	enabled := existing.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	updates := map[string]any{
		"name":               in.Name,
		"owner":              strings.TrimSpace(in.Owner),
		"team":               strings.TrimSpace(in.Team),
		"description":        strings.TrimSpace(in.Description),
		"enabled":            enabled,
		"expires_at":         in.ExpiresAt,
		"allowed_scopes":     protectionJSON(scopes),
		"allowed_server_ids": protectionJSON(serverIDs),
		"allowed_tools":      protectionJSON(tools),
		"rate_limit_rps":     in.RateLimitRPS,
		"max_concurrent":     in.MaxConcurrent,
		"version":            gorm.Expr("version + 1"),
	}
	if err := s.Repo.DB.WithContext(ctx).Model(&model.APIKey{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, err
	}
	if err := s.Repo.DB.WithContext(ctx).First(&existing, id).Error; err != nil {
		return nil, err
	}
	return &model.APIKeyCreateResult{APIKey: existing}, nil
}

func (s *Gateway) DeleteAPIKeys(ctx context.Context, ids []uint) error {
	if len(ids) == 0 {
		return ValidationError{"请选择要删除的密钥"}
	}
	res := s.Repo.DB.WithContext(ctx).Unscoped().Delete(&model.APIKey{}, ids)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != int64(len(ids)) {
		return ErrNotFound
	}
	return nil
}

func (s *Gateway) EnableAPIKey(ctx context.Context, id uint, enabled bool) error {
	res := s.Repo.DB.WithContext(ctx).Model(&model.APIKey{}).Where("id = ?", id).Updates(map[string]any{
		"enabled": enabled,
		"version": gorm.Expr("version + 1"),
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Gateway) ValidatePolicyExpression(expression string) error {
	return s.getPolicyEngine().ValidateExpression(expression)
}

func (s *Gateway) SaveAccessPolicy(ctx context.Context, id uint, in model.AccessPolicyInput) (*model.AccessPolicy, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Effect = strings.TrimSpace(in.Effect)
	in.Scope = strings.TrimSpace(in.Scope)
	in.Expression = strings.TrimSpace(in.Expression)
	if in.Name == "" || len(in.Name) > 100 {
		return nil, ValidationError{"策略名称必填，且不能超过 100 字节"}
	}
	if !slices.Contains([]string{"allow", "deny"}, in.Effect) {
		return nil, ValidationError{"策略效果须为 allow 或 deny"}
	}
	if err := s.ValidatePolicyExpression(in.Expression); err != nil {
		return nil, ValidationError{err.Error()}
	}
	priority := 100
	if in.Priority != nil {
		priority = *in.Priority
	}

	if id == 0 {
		enabled := true
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		record := model.AccessPolicy{
			Name:        in.Name,
			Description: strings.TrimSpace(in.Description),
			Enabled:     enabled,
			Priority:    priority,
			Effect:      in.Effect,
			Scope:       in.Scope,
			Expression:  in.Expression,
		}
		if err := s.Repo.DB.WithContext(ctx).Create(&record).Error; err != nil {
			return nil, uniqueConflict(err)
		}
		s.invalidatePolicyCache()
		return &record, nil
	}

	var existing model.AccessPolicy
	if err := s.Repo.DB.WithContext(ctx).First(&existing, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if in.Version != nil && *in.Version != existing.GetVersion() {
		return nil, ConflictError{"策略已变更，请刷新后重试"}
	}
	enabled := existing.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	if in.Priority == nil {
		priority = existing.Priority
	}
	updates := map[string]any{
		"name":        in.Name,
		"description": strings.TrimSpace(in.Description),
		"enabled":     enabled,
		"priority":    priority,
		"effect":      in.Effect,
		"scope":       in.Scope,
		"expression":  in.Expression,
		"version":     gorm.Expr("version + 1"),
	}
	if err := s.Repo.DB.WithContext(ctx).Model(&model.AccessPolicy{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, uniqueConflict(err)
	}
	s.invalidatePolicyCache()
	if err := s.Repo.DB.WithContext(ctx).First(&existing, id).Error; err != nil {
		return nil, err
	}
	return &existing, nil
}

func (s *Gateway) DeleteAccessPolicies(ctx context.Context, ids []uint) error {
	if len(ids) == 0 {
		return ValidationError{"请选择要删除的策略"}
	}
	res := s.Repo.DB.WithContext(ctx).Unscoped().Delete(&model.AccessPolicy{}, ids)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != int64(len(ids)) {
		return ErrNotFound
	}
	s.invalidatePolicyCache()
	return nil
}

func (s *Gateway) EnableAccessPolicy(ctx context.Context, id uint, enabled bool) error {
	res := s.Repo.DB.WithContext(ctx).Model(&model.AccessPolicy{}).Where("id = ?", id).Updates(map[string]any{
		"enabled": enabled,
		"version": gorm.Expr("version + 1"),
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	s.invalidatePolicyCache()
	return nil
}
