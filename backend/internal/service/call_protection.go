package service

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"github.com/veken/veken-mcp-gateway/internal/protection"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"github.com/veken/veken-mcp-gateway/internal/security"
	"time"
)

func protectionJSON(p any) string { b, _ := json.Marshal(p); return string(b) }
func NewConfiguredGateway(r *repo.Gateway, h *Health, calls *observation.Recorder, cfg *infra.Cfg) (*Gateway, error) {
	if cfg.Enterprise.Enabled {
		if err := enterprise.ValidateMasterKey(cfg.Security.MasterKey); err != nil {
			return nil, err
		}
		cfg.Security.BlockPrivateNetworks = true
	}
	g, err := New(r, h, calls)
	if err != nil {
		return nil, err
	}
	g.ProtectionDefaults = cfg.CallProtection
	g.NotificationSMTPEnabled = cfg.ToolChangeEmail.Enabled
	security.SetDefaultCipher(security.NewCipher(cfg.Security.MasterKey))
	g.SetAuthConfig(cfg.Auth)
	g.EnterpriseCfg = cfg.Enterprise
	var slug, master string
	if cfg.Enterprise.Enabled {
		master = cfg.Security.MasterKey
		if cfg.Enterprise.IsBuiltinPolicyEnabled() {
			slug = cfg.Enterprise.PolicySlug()
		}
	}
	policyStore, err := enterprise.NewConfiguredPolicyStore(r.DB, slug, master)
	if err != nil {
		return nil, err
	}
	g.EnterprisePolicies = policyStore
	creds, err := enterprise.NewGatewayCredentialProvider(cfg.Enterprise)
	if err != nil {
		return nil, err
	}
	g.EnterpriseCreds = creds
	if cfg.Enterprise.Enabled {
		auth, err := enterprise.NewEdDSAAuthenticator(cfg.Enterprise)
		if err != nil {
			return nil, err
		}
		g.EnterpriseAuth = auth
		if cfg.Enterprise.IsBuiltinPolicyEnabled() {
			g.BuiltinPolicyMCP = enterprise.NewBuiltinPolicyMCP(g, slug)
		}
	}
	policy, err := mcpclient.ParseNetworkPolicy(cfg.Security.BlockPrivateNetworks, cfg.Security.AllowedUpstreamCIDRs)
	if err != nil {
		return nil, err
	}
	g.securityPolicy = policy
	mcpclient.SetDefaultNetworkPolicy(policy)
	if err := g.initializeNotifications(context.Background(), cfg.ToolChangeEmail); err != nil {
		return nil, err
	}
	return g, nil
}
func (s *Gateway) CallProtectionDefaults() model.CallProtectionPolicy {
	if s.ProtectionDefaults.MaxConcurrent == 0 {
		return model.DefaultCallProtection()
	}
	return s.ProtectionDefaults
}
func (s *Gateway) validateProtection(p *model.CallProtection) error {
	if p == nil {
		return nil
	}
	if err := p.Resolve(s.CallProtectionDefaults()).Validate(); err != nil {
		return ValidationError{err.Error()}
	}
	return nil
}
func (s *Gateway) protectionScopes(server *model.Server, virtual *model.VirtualMCP) []protection.Scope {
	defaults := s.CallProtectionDefaults()
	scopes := []protection.Scope{{Key: fmt.Sprintf("server:%d", server.Id), Policy: server.Protection.Resolve(defaults)}}
	if virtual != nil {
		scopes = append(scopes, protection.Scope{Key: fmt.Sprintf("virtual:%d", virtual.Id), Policy: virtual.Protection.Resolve(defaults)})
	}
	return scopes
}
func (s *Gateway) acquireProtected(ctx context.Context, scopes []protection.Scope, serverID uint, toolName ...string) (func(), error) {
	s.initProtection()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.breakers.Check(serverID); err != nil {
		return nil, err
	}
	if len(toolName) > 0 {
		return s.limiter.AcquireTool(ctx, scopes, toolName[0])
	}
	return s.limiter.Acquire(ctx, scopes)
}

func (s *Gateway) initProtection() {
	s.limiterOnce.Do(func() {
		s.limiter = protection.New()
		s.breakers = protection.NewBreakers()
		s.breakers.OnTransition = func(id uint, kind protection.Transition, callID string) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			var server model.Server
			s.Repo.DB.WithContext(ctx).Select("name").First(&server, id)
			name := ""
			if server.Name != nil {
				name = *server.Name
			}
			event := model.CircuitEvent{ServerName: name, CallId: callID, ServerId: id, RunId: s.Repo.HealthRunId, Kind: string(kind), OccurredAt: time.Now().UTC()}
			if err := s.Repo.DB.WithContext(ctx).Create(&event).Error; err != nil {
				s.Calls.Event(ctx, "mcp.circuit.persistence_failed", true)
			}
		}
	})
}
