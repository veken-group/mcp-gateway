package observation

import "context"

// VirtualMCPInfo is the request-scoped entry snapshot used by call records,
// logs and spans. It intentionally carries no credentials.
type VirtualMCPInfo struct {
	Id   uint
	Name string
	Slug string
}

type virtualMCPKey struct{}

func WithVirtualMCP(ctx context.Context, info VirtualMCPInfo) context.Context {
	return context.WithValue(ctx, virtualMCPKey{}, info)
}

func VirtualMCPFromContext(ctx context.Context) (VirtualMCPInfo, bool) {
	info, ok := ctx.Value(virtualMCPKey{}).(VirtualMCPInfo)
	return info, ok
}
