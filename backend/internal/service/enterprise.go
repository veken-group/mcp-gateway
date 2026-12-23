package service

import (
	"context"
	"strings"

	"github.com/veken/veken-mcp-gateway/internal/enterprise"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func (s *Gateway) resolveEnterpriseUpstreamHeaders(
	ctx context.Context,
	p enterprise.Principal,
	server *model.Server,
	tool model.Tool,
	virtual *model.VirtualMCP,
) (enterprise.UpstreamHeaders, bool, error) {
	if s.EnterpriseCreds == nil || s.EnterprisePolicies == nil {
		return enterprise.UpstreamHeaders{}, false, ErrForbidden
	}
	slug := strings.TrimSpace(p.Slug)
	if slug == "" && virtual != nil {
		slug = virtual.Slug
	}
	if slug == "" && server != nil && server.Namespace != nil {
		slug = *server.Namespace
	}

	pol, err := s.EnterprisePolicies.LookupPolicy(ctx, slug, tool.GatewayName)
	if err != nil {
		return enterprise.UpstreamHeaders{}, false, err
	}
	if pol == nil || !pol.Approved || pol.CredentialMode == "" {
		return enterprise.UpstreamHeaders{}, false, ErrForbidden
	}
	mode, audience, headerName, envRef := pol.CredentialMode, pol.CredentialAudience, pol.CredentialHeader, pol.CredentialEnvRef

	upstreamID := slug
	if server != nil && server.Namespace != nil && *server.Namespace != "" {
		upstreamID = *server.Namespace
	}
	if mode == enterprise.CredSharedService && strings.TrimSpace(envRef) != "" {
		up, err := s.EnterpriseCreds.ResolveSharedHeader(headerName, envRef)
		return up, len(up.Headers) > 0, err
	}
	if audience == "" && server != nil && server.URL != nil {
		audience = *server.URL
	}
	invID := s.Calls.CallID(ctx)
	if invID == "" {
		invID = p.RunID
	}
	up, err := s.EnterpriseCreds.ResolveUpstreamHeaders(ctx, p, upstreamID, mode, audience, invID)
	disablePooling := mode == enterprise.CredTrustedUserAssertion || len(up.Headers) > 0
	return up, disablePooling, err
}
