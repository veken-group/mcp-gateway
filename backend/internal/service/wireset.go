package service

import "github.com/google/wire"

var WireSet = wire.NewSet(New, NewHealth, NewToolSyncScheduler)
