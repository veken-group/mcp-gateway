package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"github.com/veken/veken-mcp-gateway/internal/openapi"
	"github.com/veken/veken-mcp-gateway/internal/protection"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"github.com/veken/veken-mcp-gateway/internal/security"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
)

var (
	namespacePattern  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	headerNamePattern = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
)

var ErrNotFound = errors.New("记录不存在")
var ErrUnifiedMCPDisabled = errors.New("统一 /mcp 入口已停用")
var ErrConflict = errors.New("命名空间已被使用")

type ValidationError struct{ Message string }

func (e ValidationError) Error() string { return e.Message }

type Gateway struct {
	NotificationSMTPEnabled bool
	Repo                    *repo.Gateway
	Health                  *Health
	Calls                   *observation.Recorder
	mu                      sync.Mutex
	searchIndexMu           sync.Mutex
	searchIndexes           map[string]*lexicalSearchIndex
	rerankMu                sync.Mutex
	rerankCache             map[string]rerankCacheEntry
	processStartedAt        time.Time
	ProtectionDefaults      model.CallProtectionPolicy
	limiterOnce             sync.Once
	limiter                 *protection.Limiter
	breakers                *protection.Breakers
	poolOnce                sync.Once
	pool                    *mcpclient.Pool
	securityPolicy          mcpclient.NetworkPolicy
	entryCacheMu            sync.RWMutex
	entryCache              map[string]*cachedEntry
	catalogEpoch            atomic.Uint64
	AuthCfg                 infra.AuthCfg
	jwksOnce                sync.Once
	jwksVerifier            *security.JWKSVerifier
	policyEngineOnce        sync.Once
	policyEngine            *security.PolicyEngine
	policyCacheMu           sync.RWMutex
	cachedPolicies          []model.AccessPolicy
	cachedPolicyEpoch       uint64
	policyEpoch             atomic.Uint64
	EnterpriseCfg           enterprise.Config
	EnterpriseAuth          *enterprise.EdDSAAuthenticator
	EnterprisePolicies      *enterprise.PolicyStore
	EnterpriseCreds         *enterprise.GatewayCredentialProvider
	BuiltinPolicyMCP        *enterprise.BuiltinPolicyMCP
}

func (s *Gateway) getPool() *mcpclient.Pool {
	s.poolOnce.Do(func() {
		s.pool = mcpclient.NewPool(s.securityPolicy)
	})
	return s.pool
}

// Close shuts down the upstream session pool and releases idle connections.
func (s *Gateway) Close() {
	if s == nil {
		return
	}
	s.getPool().Close()
}

func New(r *repo.Gateway, health *Health, calls *observation.Recorder) (*Gateway, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.RecoverSyncRecords(ctx); err != nil {
		return nil, err
	}
	if err := r.RecoverCircuitEvents(ctx); err != nil {
		return nil, err
	}
	gateway := &Gateway{Repo: r, Health: health, Calls: calls, processStartedAt: time.Now().UTC()}
	if err := gateway.initializeCatalogBaselines(ctx); err != nil {
		return nil, err
	}
	return gateway, nil
}

func validateInput(in *model.ServerInput) error {
	if in.ToolMode != nil && *in.ToolMode != "direct" && *in.ToolMode != "search" {
		return ValidationError{"工具提供方式须为直接提供或按需搜索"}
	}
	if in.PublishMode != nil && *in.PublishMode != "auto" && *in.PublishMode != "manual" {
		return ValidationError{"发布模式须为自动或手动"}
	}

	in.Name = strings.TrimSpace(in.Name)
	in.URL = strings.TrimSpace(in.URL)
	in.Namespace = strings.TrimSpace(in.Namespace)
	if in.HealthCheckMethod != nil && *in.HealthCheckMethod != "auto" && *in.HealthCheckMethod != "ping" && *in.HealthCheckMethod != "list_tools" {
		return ValidationError{"健康检查方法无效"}
	}
	if in.Name == "" || len(in.Name) > 100 {
		return ValidationError{"名称必填，且不能超过 100 字节"}
	}
	if !namespacePattern.MatchString(in.Namespace) {
		return ValidationError{"命名空间需以小写字母开头，仅含小写字母、数字和短横线，最多 32 位"}
	}
	transportType := "streamable_http"
	if in.TransportType != nil && strings.TrimSpace(*in.TransportType) != "" {
		transportType = strings.ToLower(strings.TrimSpace(*in.TransportType))
		if !slices.Contains([]string{"streamable_http", "sse", "auto", "openapi"}, transportType) {
			return ValidationError{"传输协议须为 streamable_http、sse、auto 或 openapi"}
		}
		*in.TransportType = transportType
	}
	hasInlineOpenAPI := transportType == "openapi" && in.OpenAPISpec != nil && strings.TrimSpace(*in.OpenAPISpec) != ""
	if hasInlineOpenAPI && len(*in.OpenAPISpec) > 2<<20 {
		return ValidationError{"OpenAPI 规范内容不能超过 2 MiB"}
	}
	if in.OpenAPIBaseURL != nil && strings.TrimSpace(*in.OpenAPIBaseURL) != "" {
		bu, err := url.Parse(strings.TrimSpace(*in.OpenAPIBaseURL))
		if err != nil || (bu.Scheme != "http" && bu.Scheme != "https") || bu.Hostname() == "" || bu.User != nil || bu.Fragment != "" {
			return ValidationError{"OpenAPI 服务基础地址须为完整的 HTTP(S) URL"}
		}
		trimmed := strings.TrimRight(strings.TrimSpace(*in.OpenAPIBaseURL), "/")
		*in.OpenAPIBaseURL = trimmed
	}
	if in.URL != "" || !hasInlineOpenAPI {
		u, err := url.Parse(in.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return ValidationError{"请输入完整的 HTTP(S) MCP 地址，凭证请放入请求头"}
		}
	}
	if hasInlineOpenAPI {
		override := ""
		if in.OpenAPIBaseURL != nil {
			override = *in.OpenAPIBaseURL
		}
		tools, _, e := openapi.ParseSpec([]byte(*in.OpenAPISpec), in.URL, override)
		if e != nil {
			return ValidationError{e.Error()}
		}
		if in.URL == "" {
			meta, e := openapi.ExtractOperationMeta(*tools[0])
			if e != nil {
				return e
			}
			in.URL = meta.BaseURL
		}
	}
	if enterprise.Origin(in.URL) == "" || in.OpenAPIBaseURL != nil && *in.OpenAPIBaseURL != "" && !enterprise.SameOrigin(in.URL, *in.OpenAPIBaseURL) {
		return ValidationError{"unapproved server origin"}
	}
	if len(in.Description) > 2000 {
		return ValidationError{"描述不能超过 2000 字节"}
	}
	if in.Headers != nil {
		for k, v := range *in.Headers {
			if enterprise.ReservedHeader(k) || !headerNamePattern.MatchString(k) || strings.ContainsAny(v, "\r\n") {
				return ValidationError{"请求头名称或内容无效"}
			}
			lower := strings.ToLower(k)
			switch lower {
			case "host", "content-length", "connection", "transfer-encoding", "origin", "content-type", "accept", "upgrade", "te", "trailer":
				return ValidationError{"不能覆盖协议请求头：" + k}
			}
			if strings.HasPrefix(lower, "mcp-") || strings.HasPrefix(lower, "proxy-") || strings.HasPrefix(lower, "sec-") {
				return ValidationError{"不能覆盖协议请求头：" + k}
			}
		}
	}
	if in.AllowedParamHeaders != nil {
		if len(*in.AllowedParamHeaders) > 32 {
			return ValidationError{"允许透传的请求头数量不能超过 32 个"}
		}
		seen := map[string]bool{}
		normalized := make([]string, 0, len(*in.AllowedParamHeaders))
		for _, raw := range *in.AllowedParamHeaders {
			name := strings.ToLower(strings.TrimSpace(raw))
			if name == "" || !headerNamePattern.MatchString(name) || !strings.HasPrefix(name, "mcp-param-") {
				return ValidationError{"透传请求头名称须以 mcp-param- 开头且格式合法：" + raw}
			}
			if !seen[name] {
				seen[name] = true
				normalized = append(normalized, name)
			}
		}
		*in.AllowedParamHeaders = normalized
	}
	if in.AuthType != nil {
		if !slices.Contains([]string{"none", "static_headers", "oauth2_client_credentials"}, *in.AuthType) {
			return ValidationError{"上游认证方式须为 none、static_headers 或 oauth2_client_credentials"}
		}
	}
	if in.OAuthConfig != nil && in.OAuthConfig.TokenURL != "" {
		tu, err := url.Parse(strings.TrimSpace(in.OAuthConfig.TokenURL))
		if err != nil || (tu.Scheme != "http" && tu.Scheme != "https") || tu.Hostname() == "" || tu.User != nil || tu.Fragment != "" {
			return ValidationError{"OAuth2 Token URL 须为完整的 HTTP(S) 地址"}
		}
		in.OAuthConfig.TokenURL = strings.TrimSpace(in.OAuthConfig.TokenURL)
		in.OAuthConfig.ClientID = strings.TrimSpace(in.OAuthConfig.ClientID)
		in.OAuthConfig.Audience = strings.TrimSpace(in.OAuthConfig.Audience)
	}
	if in.AuthType != nil && *in.AuthType == "oauth2_client_credentials" {
		if in.OAuthConfig == nil || strings.TrimSpace(in.OAuthConfig.TokenURL) == "" || strings.TrimSpace(in.OAuthConfig.ClientID) == "" {
			return ValidationError{"启用 OAuth2 Client Credentials 时须填写 Token URL 与 Client ID"}
		}
	}
	return nil
}

func (s *Gateway) validateServerURLsSSRF(ctx context.Context, in model.ServerInput) error {
	if !s.securityPolicy.BlockPrivateNetworks {
		return nil
	}
	if strings.TrimSpace(in.URL) != "" {
		if err := s.securityPolicy.ValidateURL(ctx, in.URL); err != nil {
			return ValidationError{Message: err.Error()}
		}
	}
	if in.OpenAPIBaseURL != nil && strings.TrimSpace(*in.OpenAPIBaseURL) != "" {
		if err := s.securityPolicy.ValidateURL(ctx, *in.OpenAPIBaseURL); err != nil {
			return ValidationError{Message: err.Error()}
		}
	}
	if in.OAuthConfig != nil && strings.TrimSpace(in.OAuthConfig.TokenURL) != "" {
		if err := s.securityPolicy.ValidateURL(ctx, in.OAuthConfig.TokenURL); err != nil {
			return ValidationError{Message: err.Error()}
		}
	}
	return nil
}

func (s *Gateway) Save(ctx context.Context, id uint, in model.ServerInput) (*model.Server, error) {
	if err := s.validateProtection(in.Protection); err != nil {
		return nil, err
	}
	if err := validateInput(&in); err != nil {
		return nil, err
	}
	if err := s.validateServerURLsSSRF(ctx, in); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var server *model.Server
	if id != 0 {
		var err error
		server, err = s.Repo.Server(ctx, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if *server.Namespace != in.Namespace {
			return nil, ValidationError{"创建后命名空间不可修改，以保持工具名稳定"}
		}
		if in.Version != nil && *in.Version != server.GetVersion() {
			return nil, ValidationError{"服务配置已变更，请刷新后重新编辑"}
		}
	} else {
		server = &model.Server{PublishMode: "auto", Enabled: true, Status: "pending", Headers: "{}", HealthCheckEnabled: true, HealthCheckMethod: "auto", HealthGeneration: 1}
	}
	var existing int64
	if err := s.Repo.DB.WithContext(ctx).Unscoped().Model(&model.Server{}).Where("namespace = ? AND id <> ?", in.Namespace, id).Count(&existing).Error; err != nil {
		return nil, err
	}
	if existing > 0 {
		return nil, ErrConflict
	}
	if err := s.assignServerMCPPath(ctx, server, id, in); err != nil {
		return nil, err
	}
	reset := id != 0 && bindingChanged(server, in)
	if reset {
		server.Headers = "{}"
		server.OAuthConfig = ""
		if in.OAuthConfig == nil && in.AuthType == nil {
			server.AuthType = "none"
		}
		if in.OpenAPIBaseURL == nil && server.OpenAPIBaseURL != "" && !enterprise.SameOrigin(in.URL, server.OpenAPIBaseURL) {
			server.OpenAPIBaseURL = ""
		}
	}
	oldURL := server.URL
	oldEnabled, oldHealthEnabled, oldHealthMethod := server.Enabled, server.HealthCheckEnabled, server.HealthCheckMethod
	oldTransportType, oldOpenAPISpec, oldOpenAPIBaseURL := server.TransportType, server.OpenAPISpec, server.OpenAPIBaseURL
	if server.TransportType == "" {
		server.TransportType = "streamable_http"
	}
	if in.TransportType != nil && *in.TransportType != "" {
		server.TransportType = *in.TransportType
	}
	if in.OpenAPISpec != nil {
		server.OpenAPISpec = *in.OpenAPISpec
	}
	if in.OpenAPIBaseURL != nil {
		server.OpenAPIBaseURL = *in.OpenAPIBaseURL
	}
	specChanged := oldTransportType != server.TransportType || oldOpenAPISpec != server.OpenAPISpec || oldOpenAPIBaseURL != server.OpenAPIBaseURL
	headersChanged := reset
	if in.Headers != nil {
		oldPlain, decErr := security.DefaultCipher().Decrypt(server.Headers)
		if decErr != nil {
			oldPlain = server.Headers
		}
		b, _ := json.Marshal(*in.Headers)
		newPlain := string(b)
		if len(*in.Headers) == 0 {
			newPlain = "{}"
		}
		headersChanged = reset || oldPlain != newPlain
		if len(*in.Headers) > 0 {
			enc, err := security.DefaultCipher().Encrypt(newPlain)
			if err != nil {
				return nil, err
			}
			server.Headers = enc
		} else {
			server.Headers = "{}"
		}
	}
	oauthChanged := false
	if in.AuthType != nil {
		if server.AuthType != *in.AuthType {
			oauthChanged = true
		}
		server.AuthType = *in.AuthType
	} else if server.AuthType == "" {
		server.AuthType = "static_headers"
	}
	if in.OAuthConfig != nil {
		var prev model.ServerOAuthConfig
		if server.OAuthConfig != "" {
			if raw, err := security.DefaultCipher().Decrypt(server.OAuthConfig); err == nil {
				_ = json.Unmarshal([]byte(raw), &prev)
			}
		}
		cfg := *in.OAuthConfig
		if cfg.ClientSecret == "" {
			cfg.ClientSecret = prev.ClientSecret
		}
		b, _ := json.Marshal(cfg)
		oldOAuthPlain, _ := security.DefaultCipher().Decrypt(server.OAuthConfig)
		if oldOAuthPlain != string(b) {
			oauthChanged = true
		}
		enc, err := security.DefaultCipher().Encrypt(string(b))
		if err != nil {
			return nil, err
		}
		server.OAuthConfig = enc
	} else if server.AuthType != "oauth2_client_credentials" && server.OAuthConfig != "" {
		server.OAuthConfig = ""
		oauthChanged = true
	}
	if in.Protection != nil {
		server.Protection = *in.Protection
	}
	if in.AllowedParamHeaders != nil {
		server.AllowedParamHeaders = *in.AllowedParamHeaders
	}
	if in.PublishMode != nil {
		server.PublishMode = *in.PublishMode
	}
	server.Name = &in.Name
	server.Namespace = &in.Namespace
	server.URL = &in.URL
	server.Description = &in.Description
	if in.Enabled != nil {
		server.Enabled = *in.Enabled
	}
	if in.HealthCheckEnabled != nil {
		server.HealthCheckEnabled = *in.HealthCheckEnabled
	}
	if in.HealthCheckMethod != nil {
		server.HealthCheckMethod = *in.HealthCheckMethod
	}
	healthChanged := (oldURL != nil && *oldURL != in.URL) || headersChanged || oauthChanged || specChanged || oldEnabled != server.Enabled || oldHealthEnabled != server.HealthCheckEnabled || oldHealthMethod != server.HealthCheckMethod
	if id != 0 && healthChanged {
		server.HealthGeneration++
	}
	if id == 0 {
		if err := s.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			requested := server.HealthCheckEnabled
			if err := tx.WithContext(ctx).Create(server).Error; err != nil {
				return uniqueConflict(err)
			}
			if !requested {
				server.HealthCheckEnabled = false
				if err := tx.Model(&model.Server{}).Where("id = ?", server.Id).UpdateColumn("health_check_enabled", false).Error; err != nil {
					return err
				}
			}
			return saveServerToolMode(ctx, tx, server.Id, in)
		}); err != nil {
			return nil, err
		}
	} else {
		// Clear the previous endpoint's directory in the same transaction as the URL change.
		err := s.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if reset || specChanged {
				if s.EnterpriseCfg.Enabled || s.EnterprisePolicies != nil || tx.Migrator().HasTable(&enterprise.EnterpriseToolPolicy{}) {
					if err := enterprise.RevokeServerApprovals(tx, in.Namespace); err != nil {
						return err
					}
				}
			}
			if reset || (oldURL != nil && *oldURL != in.URL) || headersChanged || specChanged {
				if err := seedCatalogBaseline(tx, server); err != nil {
					return err
				}
				if err := tx.Unscoped().Where("server_id = ?", id).Delete(&model.Tool{}).Error; err != nil {
					return err
				}
				if err := supersedePending(tx, server); err != nil {
					return err
				}
				server.PendingCatalogId = 0
				server.PublishedCatalogId = 0
				server.Status = "pending"
				server.LastError = ""
				server.LastSyncedAt = nil
				server.ProtocolVersion = ""
			}
			result := tx.Model(&model.Server{}).Where("id = ?", id).Updates(map[string]any{"mcp_alias": server.MCPAlias, "publish_mode": server.PublishMode, "published_catalog_id": server.PublishedCatalogId, "latest_catalog_id": server.LatestCatalogId, "pending_catalog_id": server.PendingCatalogId, "name": in.Name, "url": in.URL, "description": in.Description, "enabled": server.Enabled, "headers": server.Headers, "auth_type": server.AuthType, "transport_type": server.TransportType, "openapi_spec": server.OpenAPISpec, "openapi_base_url": server.OpenAPIBaseURL, "oauth_config": server.OAuthConfig, "status": server.Status, "last_error": server.LastError, "last_synced_at": server.LastSyncedAt, "protocol_version": server.ProtocolVersion, "health_check_enabled": server.HealthCheckEnabled, "health_check_method": server.HealthCheckMethod, "health_generation": server.HealthGeneration, "protection": protectionJSON(server.Protection), "allowed_param_headers": protectionJSON(server.AllowedParamHeaders)}).Error
			if result != nil {
				return uniqueConflict(result)
			}
			if err := saveServerToolMode(ctx, tx, server.Id, in); err != nil {
				return err
			}
			if healthChanged {
				kind := "config_reset"
				if !server.Enabled || !server.HealthCheckEnabled {
					kind = "monitor_paused"
				} else if !oldEnabled || !oldHealthEnabled {
					kind = "monitor_resumed"
				}
				return repo.ResetServerHealth(tx, server, kind)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	s.Health.Notify()
	if id != 0 {
		s.getPool().EvictServer(id)
		security.DefaultOAuthManager().EvictServer(id)
	}
	s.InvalidateEntryCache()
	trigger := "create"
	if id != 0 {
		trigger = "update"
	}
	// A failed initial sync is a saved registration, with an actionable failed status.
	if err := s.syncLocked(ctx, server, &model.ToolSyncRecord{Trigger: trigger}); err != nil {
		return nil, err
	}
	return s.getView(ctx, server.Id)
}
func (s *Gateway) getView(ctx context.Context, id uint) (*model.Server, error) {
	server, err := s.Repo.ServerView(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return server, err
}

func (s *Gateway) Sync(ctx context.Context, id uint) (*model.Server, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	server, err := s.Repo.Server(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := s.syncLocked(ctx, server, &model.ToolSyncRecord{Trigger: "manual"}); err != nil {
		return nil, err
	}
	return s.getView(ctx, id)
}

func GatewayName(namespace, name string) string {
	return model.GatewayName(namespace, name)
}
func (s *Gateway) Test(ctx context.Context, id uint, in model.ServerInput) (int, string, error) {
	if err := s.validateProtection(in.Protection); err != nil {
		return 0, "", err
	}
	if err := validateInput(&in); err != nil {
		return 0, "", err
	}
	if err := s.validateServerURLsSSRF(ctx, in); err != nil {
		return 0, "", err
	}
	server := &model.Server{URL: &in.URL, Headers: "{}"}
	if id != 0 {
		stored, err := s.Repo.Server(ctx, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, "", ErrNotFound
		}
		if err != nil {
			return 0, "", err
		}
		if !bindingChanged(stored, in) {
			server.Headers = stored.Headers
			server.OAuthConfig = stored.OAuthConfig
			server.AuthType = stored.AuthType
		}
		server.TransportType = stored.TransportType
		server.OpenAPISpec = stored.OpenAPISpec
		if enterprise.SameOrigin(in.URL, stored.OpenAPIBaseURL) {
			server.OpenAPIBaseURL = stored.OpenAPIBaseURL
		}
	}
	if in.Headers != nil {
		b, _ := json.Marshal(*in.Headers)
		server.Headers = string(b)
	}
	if in.AuthType != nil {
		server.AuthType = *in.AuthType
	}
	if in.TransportType != nil {
		server.TransportType = *in.TransportType
	} else if server.TransportType == "" {
		server.TransportType = "streamable_http"
	}
	if in.OpenAPISpec != nil {
		server.OpenAPISpec = *in.OpenAPISpec
	}
	if in.OpenAPIBaseURL != nil {
		server.OpenAPIBaseURL = *in.OpenAPIBaseURL
	}
	if in.OAuthConfig != nil {
		var prev model.ServerOAuthConfig
		if server.OAuthConfig != "" {
			if raw, err := security.DefaultCipher().Decrypt(server.OAuthConfig); err == nil {
				_ = json.Unmarshal([]byte(raw), &prev)
			}
		}
		cfg := *in.OAuthConfig
		if cfg.ClientSecret == "" {
			cfg.ClientSecret = prev.ClientSecret
		}
		b, _ := json.Marshal(cfg)
		server.OAuthConfig = string(b)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if server.TransportType == "openapi" {
		tools, version, err := openapi.DiscoverTools(ctx, s.getPool().HTTPTransport(), server)
		return len(tools), version, err
	}
	tools, version, err := mcpclient.DiscoverTools(ctx, server)
	return len(tools), version, err
}
func (s *Gateway) Delete(ctx context.Context, id uint) error {
	return s.BatchDelete(ctx, []uint{id})
}
func (s *Gateway) BatchDelete(ctx context.Context, ids []uint) error {
	if len(ids) == 0 {
		return ValidationError{"请选择要删除的服务"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.Health.Notify()
	err := s.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.ToolCatalogRevision{}).Where("server_id IN ? AND status='pending'", ids).Update("status", "superseded").Error; err != nil {
			return err
		}
		result := tx.Unscoped().Delete(&model.Server{}, ids)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != int64(len(ids)) {
			return ErrNotFound
		}
		if err := tx.Where("server_id IN ?", ids).Delete(&model.ServerHealthState{}).Error; err != nil {
			return err
		}
		return tx.Unscoped().Where("server_id IN ?", ids).Delete(&model.Tool{}).Error
	})
	if err == nil {
		for _, id := range ids {
			s.getPool().EvictServer(id)
			security.DefaultOAuthManager().EvictServer(id)
		}
		s.InvalidateEntryCache()
	}
	return err
}
func (s *Gateway) Enable(ctx context.Context, id uint, enabled bool, tool bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tool {
		result := s.Repo.DB.WithContext(ctx).Model(&model.Tool{}).Where("id = ?", id).Update("enabled", enabled)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrNotFound
		}
		s.InvalidateEntryCache()
		return nil
	}
	defer s.Health.Notify()
	err := s.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var server model.Server
		if err := tx.First(&server, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if server.Enabled == enabled {
			return nil
		}
		server.Enabled = enabled
		server.HealthGeneration++
		if err := tx.Model(&model.Server{}).Where("id = ?", id).Updates(map[string]any{"enabled": enabled, "health_generation": server.HealthGeneration}).Error; err != nil {
			return err
		}
		kind := "monitor_paused"
		if enabled {
			kind = "monitor_resumed"
		}
		return repo.ResetServerHealth(tx, &server, kind)
	})
	if err == nil {
		s.getPool().EvictServer(id)
		security.DefaultOAuthManager().EvictServer(id)
		s.InvalidateEntryCache()
	}
	return err
}

func (s *Gateway) MCPServer(ctx context.Context) (*mcp.Server, error) {
	return s.entryMCPServer(ctx, "global")
}

// routeToolCall owns the shared upstream connection and call path for both the
// unified and virtual endpoints. Callers must validate enabled/membership first.
func (s *Gateway) routeToolCall(ctx context.Context, request *mcp.CallToolRequest, tool model.Tool, server *model.Server, virtual *model.VirtualMCP) (*mcp.CallToolResult, error) {
	if authErr := s.AuthorizeTool(ctx, EntryScopeFromContext(ctx), server.Id, *server.Namespace, tool.GatewayName, tool.Name, parseToolAnnotations(tool.Definition), "call"); authErr != nil {
		return nil, &jsonrpc.Error{Code: -32003, Message: authErr.Error()}
	}
	scopes := s.protectionScopes(server, virtual)
	if principal, ok := security.PrincipalFromContext(ctx); ok && principal.APIKey != nil && (principal.APIKey.RateLimitRPS > 0 || principal.APIKey.MaxConcurrent > 0) {
		keyPolicy := s.CallProtectionDefaults()
		if principal.APIKey.RateLimitRPS > 0 {
			keyPolicy.RequestsPerSecond = principal.APIKey.RateLimitRPS
		}
		if principal.APIKey.MaxConcurrent > 0 {
			keyPolicy.MaxConcurrent = principal.APIKey.MaxConcurrent
		}
		scopes = append(scopes, protection.Scope{
			Key:    fmt.Sprintf("apikey:%d", principal.APIKey.Id),
			Policy: keyPolicy,
		})
	}
	policy := scopes[0].Policy
	for _, scope := range scopes[1:] {
		policy.ConnectTimeoutMs = min(policy.ConnectTimeoutMs, scope.Policy.ConnectTimeoutMs)
		policy.ExecuteTimeoutMs = min(policy.ExecuteTimeoutMs, scope.Policy.ExecuteTimeoutMs)
		policy.TotalTimeoutMs = min(policy.TotalTimeoutMs, scope.Policy.TotalTimeoutMs)
	}
	// Total deadline includes time already spent validating and resolving the tool.
	deadline := s.Calls.StartedAt(ctx).Add(time.Duration(policy.TotalTimeoutMs) * time.Millisecond)
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	s.Calls.Route(ctx, &tool, server)
	queueStart := time.Now()
	queueCtx, queueSpan := s.Calls.Phase(ctx, "mcp.admission.wait")
	release, err := s.acquireProtected(queueCtx, scopes, server.Id, tool.GatewayName)
	s.Calls.Queued(ctx, time.Since(queueStart), err)
	observation.EndPhase(queueSpan, err)
	if err != nil {
		return nil, err
	}

	defer release()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	complete, err := s.breakers.Begin(server.Id, s.Calls.CallID(ctx))
	if err != nil {
		return nil, err
	}
	outcome := protection.Neutral
	defer func() {
		if transition := complete(outcome); transition != "" {
			attrs := []attribute.KeyValue{attribute.Int("veken.mcp.server.id", int(server.Id)), attribute.String("veken.mcp.namespace", *server.Namespace), attribute.String("circuit.transition", string(transition))}
			s.Calls.Event(ctx, "mcp.circuit."+string(transition), transition == protection.CircuitOpened, attrs...)
			trace.SpanFromContext(ctx).AddEvent("circuit."+string(transition), trace.WithAttributes(attrs...))
		}
	}()
	var forwarded http.Header
	if request.Extra != nil {
		forwarded = request.Extra.Header
	}
	var enterpriseUpHeaders http.Header
	var disablePooling bool
	if s.EnterpriseCfg.Enabled && s.EnterpriseCreds == nil {
		return nil, ErrForbidden
	}
	if s.EnterpriseCreds != nil {
		if ep, ok := enterprise.PrincipalFromContext(ctx); ok {
			upHeaders, disablePool, credErr := s.resolveEnterpriseUpstreamHeaders(ctx, ep, server, tool, virtual)
			if credErr != nil {
				outcome = protection.Failed
				return nil, fmt.Errorf("resolve upstream enterprise credentials: %w", credErr)
			}
			disablePooling = disablePool
			if len(upHeaders.Headers) > 0 {
				ctx = enterprise.WithUpstreamHeaders(ctx, upHeaders)
				enterpriseUpHeaders = http.Header{}
				for k, v := range upHeaders.Headers {
					enterpriseUpHeaders.Set(k, v)
				}
			}
		}
	}
	if server.TransportType == "openapi" {
		var def mcp.Tool
		if err := json.Unmarshal([]byte(tool.Definition), &def); err != nil {
			outcome = protection.Failed
			return nil, fmt.Errorf("解析 OpenAPI 工具定义失败: %w", err)
		}
		if err := s.dispatchGate(ctx, tool, request); err != nil {
			return nil, err
		}
		s.Calls.Connected(ctx, 0)
		callCtx, callCancel := context.WithTimeout(ctx, time.Duration(policy.ExecuteTimeoutMs)*time.Millisecond)
		defer callCancel()
		callCtx, span := s.Calls.Upstream(callCtx, tool.Name)
		executeStart := time.Now()
		result, callErr := openapi.Execute(callCtx, s.getPool().HTTPTransport(), server, def, request.Params.Arguments, forwarded)
		if callErr != nil && callCtx.Err() != nil {
			callErr = callCtx.Err()
		}
		if callErr == nil {
			s.maybeRecordTaskResult(ctx, EntryScopeFromContext(ctx), server, tool, request.Params.Meta, result)
		}
		if ctx.Err() != context.Canceled {
			if errors.Is(callErr, context.DeadlineExceeded) {
				outcome = protection.Failed
			} else if callErr == nil && result != nil && !result.IsError {
				outcome = protection.Successful
			}
		}
		s.Calls.Executed(ctx, time.Since(executeStart), result, callErr)
		observation.EndUpstream(span, result, callErr)
		return result, callErr
	}
	s.Calls.Connecting(ctx)
	connectStart := time.Now()
	connectCtx, connectCancel := context.WithTimeout(ctx, time.Duration(policy.ConnectTimeoutMs)*time.Millisecond)
	connectCtx, connectSpan := s.Calls.Phase(connectCtx, "mcp.upstream.connect")
	session, releaseSession, err := s.acquireSessionWithEnterprise(connectCtx, ctx, server, forwarded, enterpriseUpHeaders, disablePooling, request.Params.Meta, request.Session, request.Params.GetProgressToken())
	connectCancel()
	observation.EndPhase(connectSpan, err)
	if err != nil {
		s.Calls.ConnectFailed(ctx, time.Since(connectStart))
		if !errors.Is(err, context.Canceled) && ctx.Err() != context.Canceled {
			outcome = protection.Failed
		}
		return nil, err
	}
	sessionHealthy := false
	defer func() { releaseSession(sessionHealthy) }()
	s.Calls.Connected(ctx, time.Since(connectStart))
	if err := s.dispatchGate(ctx, tool, request); err != nil {
		return nil, err
	}
	trace.SpanFromContext(ctx).SetAttributes(attribute.String("mcp.protocol.version", session.InitializeResult().ProtocolVersion))
	callCtx, callCancel := context.WithTimeout(ctx, time.Duration(policy.ExecuteTimeoutMs)*time.Millisecond)
	defer callCancel()
	callCtx, span := s.Calls.Upstream(callCtx, tool.Name)
	requestMeta := cloneForwardMeta(request.Params.Meta)
	meta := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(callCtx, meta)
	for key, value := range meta {
		requestMeta[key] = value
	}
	executeStart := time.Now()
	result, callErr := session.CallTool(mcpclient.UpstreamContext(callCtx), &mcp.CallToolParams{
		Name:           tool.Name,
		Arguments:      request.Params.Arguments,
		Meta:           requestMeta,
		InputResponses: request.Params.InputResponses,
		RequestState:   request.Params.RequestState,
	})
	// SDK errors can hide a wrapped cancellation; retain the stage's deadline cause.
	if callErr != nil && callCtx.Err() != nil {
		callErr = callCtx.Err()
	}
	if callErr == nil {
		sessionHealthy = true
		if err := validateElicitationResult(result); err != nil {
			result = nil
			callErr = err
		} else {
			s.maybeRecordTaskResult(ctx, EntryScopeFromContext(ctx), server, tool, request.Params.Meta, result)
		}
	}

	if ctx.Err() != context.Canceled {
		if errors.Is(callErr, context.DeadlineExceeded) {
			outcome = protection.Failed
		} else if callErr == nil && result != nil && !result.IsError && !result.NeedsInput() {
			outcome = protection.Successful
		}
	}
	s.Calls.Executed(ctx, time.Since(executeStart), result, callErr)
	observation.EndUpstream(span, result, callErr)
	return result, callErr
}

func downstreamClientCapabilities(request *mcp.CallToolRequest) *mcp.ClientCapabilities {
	var raw *mcp.ClientCapabilities
	if request != nil && request.Params != nil && request.Params.Meta != nil {
		if v, ok := request.Params.Meta[mcp.MetaKeyClientCapabilities]; ok && v != nil {
			if data, err := json.Marshal(v); err == nil {
				var parsed mcp.ClientCapabilities
				if json.Unmarshal(data, &parsed) == nil {
					raw = &parsed
				}
			}
		}
	}
	if raw == nil && request != nil && request.Session != nil {
		if initParams := request.Session.InitializeParams(); initParams != nil {
			raw = initParams.Capabilities
		}
	}
	if raw == nil {
		return nil
	}
	sanitized := &mcp.ClientCapabilities{
		Elicitation: raw.Elicitation,
	}
	if len(raw.Extensions) > 0 {
		ext := make(map[string]any, len(raw.Extensions))
		for k, v := range raw.Extensions {
			ext[k] = v
		}
		sanitized.Extensions = ext
	}
	return sanitized
}

func cloneForwardMeta(src mcp.Meta) mcp.Meta {
	dst := mcp.Meta{}
	for k, v := range src {
		switch k {
		case mcp.MetaKeyProtocolVersion, mcp.MetaKeySubscriptionID, mcp.MetaKeyClientCapabilities, mcp.MetaKeyClientInfo, mcp.MetaKeyServerInfo:
			continue
		default:
			dst[k] = v
		}
	}
	return dst
}

func validateElicitationResult(result *mcp.CallToolResult) error {
	if result == nil || !result.NeedsInput() {
		return nil
	}
	for _, req := range result.InputRequests {
		elicit, ok := req.(*mcp.ElicitParams)
		if !ok || elicit == nil {
			continue
		}
		if elicit.Mode == "url" || elicit.URL != "" {
			parsed, err := url.Parse(strings.TrimSpace(elicit.URL))
			if err != nil || parsed.Host == "" {
				return fmt.Errorf("上游返回了无效的 Elicitation 链接")
			}
			scheme := strings.ToLower(parsed.Scheme)
			host := strings.ToLower(parsed.Hostname())
			isLocal := host == "localhost" || host == "127.0.0.1" || host == "::1"
			if scheme != "https" && !(scheme == "http" && isLocal) {
				return fmt.Errorf("上游返回了不安全的 Elicitation 链接")
			}
		}
	}
	return nil
}

// Inherit only within the same approved endpoint and OAuth client binding.
func bindingChanged(stored *model.Server, in model.ServerInput) bool {
	if stored.URL == nil || *stored.URL != in.URL || !enterprise.SameOrigin(*stored.URL, in.URL) {
		return true
	}
	if in.OpenAPIBaseURL != nil && *in.OpenAPIBaseURL != stored.OpenAPIBaseURL {
		return true
	}
	if stored.OpenAPIBaseURL != "" && !enterprise.SameOrigin(in.URL, stored.OpenAPIBaseURL) {
		return true
	}
	if in.OAuthConfig != nil {
		var prev model.ServerOAuthConfig
		raw, err := security.DefaultCipher().Decrypt(stored.OAuthConfig)
		if err != nil || raw != "" && json.Unmarshal([]byte(raw), &prev) != nil {
			return true
		}
		if prev.TokenURL != in.OAuthConfig.TokenURL || prev.ClientID != in.OAuthConfig.ClientID {
			return true
		}
	}
	return false
}
