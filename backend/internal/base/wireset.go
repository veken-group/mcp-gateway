package base

import (
	"github.com/google/wire"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/base/infra/db"
	"github.com/veken/veken-mcp-gateway/internal/base/server"
	"github.com/veken/veken-mcp-gateway/internal/observation"
)

var WireSet = wire.NewSet(
	infra.ProvideCfg,
	infra.ProvideSysCfg,
	infra.ProvideLogCfg,
	infra.ProvideDbCfg,
	infra.ProvideWebCfg,
	infra.ProvideEnterpriseCfg,
	infra.ProvideToolSyncCfg,
	infra.ProvideHealthCheckCfg,
	infra.ProvideLog,
	observation.New,
	db.ProvideService,
	server.NewHttpServer,
)
