package repo

import "github.com/google/wire"

var WireSet = wire.NewSet(NewGateway)
