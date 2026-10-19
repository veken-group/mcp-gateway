package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
)

var (
	namespacePattern  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	headerNamePattern = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")
	toolNamePattern   = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

var ErrNotFound = errors.New("记录不存在")
var ErrConflict = errors.New("命名空间已被使用")

type ValidationError struct{ Message string }

func (e ValidationError) Error() string { return e.Message }

type Gateway struct {
	Repo   *repo.Gateway
	Health *Health
	Calls  *observation.Recorder
	mu     sync.Mutex
}

func New(r *repo.Gateway, health *Health, calls *observation.Recorder) (*Gateway, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.RecoverSyncRecords(ctx); err != nil {
		return nil, err
	}
	return &Gateway{Repo: r, Health: health, Calls: calls}, nil
}

func validateInput(in *model.ServerInput) error {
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
	u, err := url.Parse(in.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return ValidationError{"请输入完整的 HTTP(S) MCP 地址，凭证请放入请求头"}
	}
	if len(in.Description) > 2000 {
		return ValidationError{"描述不能超过 2000 字节"}
	}
	if in.Headers != nil {
		for k, v := range *in.Headers {
			if !headerNamePattern.MatchString(k) || strings.ContainsAny(v, "\r\n") {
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
	return nil
}

func (s *Gateway) Save(ctx context.Context, id uint, in model.ServerInput) (*model.Server, error) {
	if err := validateInput(&in); err != nil {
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
		server = &model.Server{Enabled: true, Status: "pending", Headers: "{}", HealthCheckEnabled: true, HealthCheckMethod: "auto", HealthGeneration: 1}
	}
	var existing int64
	if err := s.Repo.DB.WithContext(ctx).Unscoped().Model(&model.Server{}).Where("namespace = ? AND id <> ?", in.Namespace, id).Count(&existing).Error; err != nil {
		return nil, err
	}
	if existing > 0 {
		return nil, ErrConflict
	}
	oldURL := server.URL
	oldEnabled, oldHealthEnabled, oldHealthMethod := server.Enabled, server.HealthCheckEnabled, server.HealthCheckMethod
	headersChanged := false
	if in.Headers != nil {
		b, _ := json.Marshal(*in.Headers)
		headersChanged = server.Headers != string(b)
		server.Headers = string(b)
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
	healthChanged := (oldURL != nil && *oldURL != in.URL) || headersChanged || oldEnabled != server.Enabled || oldHealthEnabled != server.HealthCheckEnabled || oldHealthMethod != server.HealthCheckMethod
	if id != 0 && healthChanged {
		server.HealthGeneration++
	}
	if id == 0 {
		if err := s.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			requested := server.HealthCheckEnabled
			if err := s.Repo.Servers.Create(ctx, tx, server); err != nil {
				return err
			}
			if !requested {
				server.HealthCheckEnabled = false
				return tx.Model(&model.Server{}).Where("id = ?", server.Id).UpdateColumn("health_check_enabled", false).Error
			}
			return nil
		}); err != nil {
			return nil, err
		}
	} else {
		// Clear the previous endpoint's directory in the same transaction as the URL change.
		err := s.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if (oldURL != nil && *oldURL != in.URL) || headersChanged {
				if err := tx.Unscoped().Where("server_id = ?", id).Delete(&model.Tool{}).Error; err != nil {
					return err
				}
				server.Status = "pending"
				server.LastError = ""
				server.LastSyncedAt = nil
				server.ProtocolVersion = ""
			}
			result := tx.Model(&model.Server{}).Where("id = ?", id).Updates(map[string]any{"name": in.Name, "url": in.URL, "description": in.Description, "enabled": server.Enabled, "headers": server.Headers, "status": server.Status, "last_error": server.LastError, "last_synced_at": server.LastSyncedAt, "protocol_version": server.ProtocolVersion, "health_check_enabled": server.HealthCheckEnabled, "health_check_method": server.HealthCheckMethod, "health_generation": server.HealthGeneration}).Error
			if result != nil {
				return result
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
	// Plain names remain readable; other names use an injective UTF-8 hex encoding.
	encoded := name
	if !toolNamePattern.MatchString(name) || strings.HasPrefix(name, "u_") || strings.HasPrefix(name, "h_") {
		encoded = "u_" + hex.EncodeToString([]byte(name))
	}
	result := namespace + "__" + encoded
	if len(result) > 128 {
		sum := sha256.Sum256([]byte(name))
		result = namespace + "__h_" + hex.EncodeToString(sum[:])
	}
	return result
}
func (s *Gateway) Test(ctx context.Context, id uint, in model.ServerInput) (int, string, error) {
	if err := validateInput(&in); err != nil {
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
		server.Headers = stored.Headers
	}
	if in.Headers != nil {
		b, _ := json.Marshal(*in.Headers)
		server.Headers = string(b)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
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
	return s.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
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
		return nil
	}
	defer s.Health.Notify()
	return s.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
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
}

func (s *Gateway) MCPServer(ctx context.Context) (*mcp.Server, error) {
	tools, err := s.Repo.Tools(ctx, true)
	if err != nil {
		return nil, err
	}
	gateway := mcp.NewServer(&mcp.Implementation{Name: "veken-mcp-gateway", Version: "0.1.0"}, &mcp.ServerOptions{
		SupportedProtocolVersions: []string{model.ProtocolVersion}, Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
		Instructions: "集团 MCP 工具统一入口。工具名称包含来源 Server 的稳定命名空间。",
	})
	for _, row := range tools {
		var definition mcp.Tool
		if err = json.Unmarshal([]byte(row.Definition), &definition); err != nil {
			return nil, err
		}
		definition.Name = row.GatewayName
		gateway.AddTool(&definition, func(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var current model.Tool
			if err := s.Repo.DB.WithContext(ctx).First(&current, row.Id).Error; err != nil {
				return nil, fmt.Errorf("工具已移除，请刷新工具列表")
			}
			server, err := s.Repo.Server(ctx, current.ServerId)
			if err != nil || !server.Enabled || !current.Enabled {
				return nil, errors.New("工具或所属 Server 已停用")
			}
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			var forwarded http.Header
			if request.Extra != nil {
				forwarded = request.Extra.Header
			}
			s.Calls.Route(ctx, &current, server)
			connectStart := time.Now()
			connectCtx, connectSpan := s.Calls.Phase(ctx, "mcp.upstream.connect")
			session, err := mcpclient.Connect(connectCtx, server, forwarded)
			observation.EndPhase(connectSpan, err)
			if err != nil {
				s.Calls.ConnectFailed(ctx, time.Since(connectStart))
				return nil, err
			}
			defer session.Close()
			s.Calls.Connected(ctx, time.Since(connectStart))
			trace.SpanFromContext(ctx).SetAttributes(attribute.String("mcp.protocol.version", session.InitializeResult().ProtocolVersion))
			callCtx, span := s.Calls.Upstream(ctx, current.Name)
			meta := propagation.MapCarrier{}
			propagation.TraceContext{}.Inject(callCtx, meta)
			requestMeta := mcp.Meta{}
			for key, value := range meta {
				requestMeta[key] = value
			}
			executeStart := time.Now()
			result, callErr := session.CallTool(mcpclient.UpstreamContext(callCtx), &mcp.CallToolParams{Name: current.Name, Arguments: request.Params.Arguments, Meta: requestMeta})
			s.Calls.Executed(ctx, time.Since(executeStart), result, callErr)
			observation.EndUpstream(span, result, callErr)
			return result, callErr
		})
	}
	gateway.AddReceivingMiddleware(s.Calls.Middleware)
	return gateway, nil
}
