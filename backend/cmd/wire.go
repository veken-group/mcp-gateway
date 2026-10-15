//go:build wireinject

package main

import (
	"github.com/google/wire"
	"github.com/veken/veken-mcp-gateway/internal/base"
	"github.com/veken/veken-mcp-gateway/internal/base/server"
	"github.com/veken/veken-mcp-gateway/internal/handler"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"github.com/veken/veken-mcp-gateway/internal/router"
	"github.com/veken/veken-mcp-gateway/internal/service"
)

func InitHttpServer() (*server.HttpServer, func(), error) {
	wire.Build(base.WireSet, repo.WireSet, service.WireSet, handler.WireSet, router.WireSet)
	return nil, nil, nil
}
