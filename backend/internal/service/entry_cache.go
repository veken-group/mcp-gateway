package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
)

type cachedEntry struct {
	epoch     uint64
	stateless http.Handler
	stateful  http.Handler
}

// InvalidateEntryCache bumps the catalog epoch and clears cached entry servers/handlers.
func (g *Gateway) InvalidateEntryCache() {
	if g == nil {
		return
	}
	g.catalogEpoch.Add(1)
	g.entryCacheMu.Lock()
	g.entryCache = nil
	g.entryCacheMu.Unlock()
}

// EntryHandlers returns cached stateless and stateful StreamableHTTP handlers for scope.
func (g *Gateway) EntryHandlers(ctx context.Context, scope string) (stateless http.Handler, stateful http.Handler, err error) {
	epoch := g.catalogEpoch.Load()
	g.entryCacheMu.RLock()
	if g.entryCache != nil {
		if entry, ok := g.entryCache[scope]; ok && entry.epoch == epoch {
			g.entryCacheMu.RUnlock()
			return entry.stateless, entry.stateful, nil
		}
	}
	g.entryCacheMu.RUnlock()

	server, err := g.entryMCPServer(ctx, scope)
	if err != nil {
		return nil, nil, err
	}
	statelessHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		Stateless:                    true,
		MaxRequestBodyBytes:          2 << 20,
		PropagateRequestCancellation: true,
	})
	statefulHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		Stateless:           false,
		SessionTimeout:      10 * time.Minute,
		MaxRequestBodyBytes: 2 << 20,
	})

	g.entryCacheMu.Lock()
	if g.entryCache == nil {
		g.entryCache = map[string]*cachedEntry{}
	}
	if g.catalogEpoch.Load() == epoch {
		g.entryCache[scope] = &cachedEntry{
			epoch:     epoch,
			stateless: statelessHandler,
			stateful:  statefulHandler,
		}
	}
	g.entryCacheMu.Unlock()
	return statelessHandler, statefulHandler, nil
}

func (g *Gateway) GlobalMCPHandlers(ctx context.Context) (http.Handler, http.Handler, error) {
	return g.EntryHandlers(ctx, "global")
}

func (g *Gateway) ServerMCPHandlers(ctx context.Context, id uint) (http.Handler, http.Handler, error) {
	return g.EntryHandlers(ctx, fmt.Sprintf("server:%d", id))
}

func (g *Gateway) VirtualMCPHandlers(ctx context.Context, slug string) (http.Handler, http.Handler, *model.VirtualMCP, error) {
	value, err := g.Repo.VirtualMCPBySlug(ctx, slug)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil, ErrVirtualMCPNotFound
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if !value.Enabled {
		return nil, nil, value, ErrVirtualMCPDisabled
	}
	stateless, stateful, err := g.EntryHandlers(ctx, fmt.Sprintf("virtual:%d", value.Id))
	return stateless, stateful, value, err
}
