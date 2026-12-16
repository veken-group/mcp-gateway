package db

import (
	"os"
	"path/filepath"

	"github.com/glebarez/sqlite"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func ProvideService(config *infra.DbCfg) (*gorm.DB, func(), error) {
	if err := os.MkdirAll(filepath.Dir(config.Path), 0700); err != nil {
		return nil, nil, err
	}
	db, err := open(config.Path)
	if err != nil {
		return nil, nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, err
	}
	return db, func() { _ = sqlDB.Close() }, nil
}

func open(path string) (_ *gorm.DB, err error) {
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), IgnoreRelationshipsWhenMigrating: true})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = sqlDB.Close()
		}
	}()
	sqlDB.SetMaxOpenConns(1)
	if err = db.Exec("PRAGMA busy_timeout = 5000").Error; err != nil {
		return nil, err
	}
	if err = db.Exec("PRAGMA journal_mode = WAL").Error; err != nil {
		return nil, err
	}
	if err = db.AutoMigrate(&model.SearchConfig{}, &model.SearchEntry{}, &model.SearchProfile{}, &model.SearchVector{}, &model.NotificationSetting{}, &model.AlertState{}, &model.Notification{}, &model.NotificationCursor{}, &model.NotificationReceipt{}, &model.Server{}, &model.ToolCatalogRevision{}, &model.Tool{}, &model.ToolSyncRecord{}, &model.ServerHealthState{}, &model.ServerHealthEvent{}, &model.ToolCallRecord{}, &model.CircuitEvent{}, &model.VirtualMCP{}, &model.VirtualMCPSource{}, &model.VirtualMCPSourceTool{}, &model.APIKey{}, &model.AccessPolicy{}, &model.MCPTask{}); err != nil {
		return nil, err
	}
	return db, nil
}
