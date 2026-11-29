package infra

import (
	"github.com/ronannnn/infra/components/log"
	"go.uber.org/zap"
)

func ProvideLog(config *log.Cfg) (*zap.SugaredLogger, func(), error) {
	logger, err := log.New(config)
	if err != nil {
		return nil, nil, err
	}
	return logger, func() { _ = logger.Sync() }, nil
}
