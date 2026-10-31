package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"gorm.io/gorm"
)

// Keep one source of truth for a Server's entry, committed with its registration.
func saveServerToolMode(ctx context.Context, tx *gorm.DB, id uint, in model.ServerInput) error {
	if in.ToolMode == nil {
		return nil
	}
	entry := model.SearchEntry{Scope: fmt.Sprintf("server:%d", id), Mode: "direct"}
	err := tx.First(&entry, "scope = ?", entry.Scope).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if entry.Mode == *in.ToolMode {
		return nil
	}
	if (in.ToolModeVersion != nil && *in.ToolModeVersion != entry.Version) || (entry.Version != 0 && in.ToolModeVersion == nil) {
		return ConflictError{"Server 入口配置已变更，请刷新后重新编辑"}
	}
	expected := entry.Version
	entry.Mode = *in.ToolMode
	entry.Version++
	return searchConflict(repo.SaveSearchRevision(ctx, tx, &entry, expected))
}
