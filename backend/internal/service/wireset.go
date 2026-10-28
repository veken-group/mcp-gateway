package service

import "github.com/google/wire"

var WireSet = wire.NewSet(NewConfiguredGateway, NewHealth, NewToolSyncScheduler, NewNotificationWorker)
