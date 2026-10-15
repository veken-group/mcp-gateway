package router

import "github.com/google/wire"

var WireSet = wire.NewSet(NewApiV1Router)
