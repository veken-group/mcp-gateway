package service

import (
	"context"
	"errors"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ToolSearchIndexView struct {
	ToolID     uint       `json:"toolId"`
	Configured bool       `json:"configured"`
	Available  bool       `json:"available"`
	Indexed    bool       `json:"indexed"`
	Stale      bool       `json:"stale"`
	UpdatedAt  *time.Time `json:"updatedAt"`
}

func (g *Gateway) singleSearchDocument(ctx context.Context, toolID uint) (*searchDocument, bool, error) {
	var tool model.Tool
	if err := g.Repo.DB.WithContext(ctx).First(&tool, toolID).Error; err != nil {
		return nil, false, monitorError(err)
	}
	server, err := g.Repo.Server(ctx, tool.ServerId)
	if err != nil {
		return nil, false, monitorError(err)
	}
	docs, err := g.searchDocuments(ctx, []model.Tool{tool})
	if err != nil {
		return nil, false, err
	}
	return &docs[0], tool.Enabled && server.Enabled, nil
}

// Rebuild only this tool. Keep the previous vector if generation or freshness checks fail.
func (g *Gateway) ToolSearchIndex(ctx context.Context, toolID uint, rebuild bool) (*ToolSearchIndexView, error) {
	doc, available, err := g.singleSearchDocument(ctx, toolID)
	if err != nil {
		return nil, err
	}
	settings, err := g.SearchSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := &ToolSearchIndexView{ToolID: toolID, Available: available, Configured: settings.Embedding.BaseURL != ""}
	if !rebuild {
		var row model.SearchVector
		err := g.Repo.DB.WithContext(ctx).First(&row, "tool_id = ?", toolID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out.UpdatedAt = &row.UpdatedAt
		out.Indexed = out.Configured && row.Fingerprint == vectorFingerprint(*doc, settings.Embedding) && validVector(row.Vector)
		out.Stale = !out.Indexed
		return out, nil
	}
	if !out.Configured {
		return nil, ValidationError{"请先配置 Embedding 模型"}
	}
	if !available {
		return nil, ValidationError{"工具或所属 Server 已停用，无法重新向量化"}
	}
	vectors, err := g.embedSearch(ctx, settings, []string{doc.Text})
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	fresh, enabled, err := g.singleSearchDocument(ctx, toolID)
	if err != nil {
		return nil, err
	}
	current, err := g.SearchSettings(ctx)
	if err != nil {
		return nil, err
	}
	fingerprint := vectorFingerprint(*doc, settings.Embedding)
	if !enabled || current.Version != settings.Version || vectorFingerprint(*fresh, current.Embedding) != fingerprint {
		return nil, ConflictError{"工具定义、已发布检索信息或模型配置已变化，请重试"}
	}
	row := model.SearchVector{ToolID: toolID, Fingerprint: fingerprint, Vector: vectors[0], UpdatedAt: time.Now().UTC()}
	if err := g.Repo.DB.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tool_id"}}, DoUpdates: clause.AssignmentColumns([]string{"fingerprint", "vector", "updated_at"})}).Create(&row).Error; err != nil {
		return nil, err
	}
	out.Indexed, out.UpdatedAt = true, &row.UpdatedAt
	return out, nil
}
