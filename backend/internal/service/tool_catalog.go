package service

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/observation"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"go.opentelemetry.io/otel/attribute"
	"gorm.io/gorm"
)

var errSyncAttemptRecorded = errors.New("sync attempt already recorded")

func (s *Gateway) syncLocked(ctx context.Context, server *model.Server, record *model.ToolSyncRecord) (returnErr error) {
	var before int64
	if err := s.Repo.DB.WithContext(ctx).Model(&model.Tool{}).Where("server_id = ?", server.Id).Count(&before).Error; err != nil {
		return err
	}
	record.ServerId = server.Id
	record.ServerName = *server.Name
	record.Namespace = *server.Namespace
	record.Status = "running"
	record.StartedAt = time.Now().UTC()
	record.ToolsBefore = int(before)
	record.ToolsAfter = int(before)
	if record.Attempt == 0 {
		record.Attempt = 1
	}
	created, err := s.Repo.StartSyncRecord(ctx, record)
	if err != nil {
		return err
	}
	if !created {
		return errSyncAttemptRecorded
	}

	ctx, op := s.Calls.StartOperation(ctx, "sync", server, record.Trigger)
	var operationErr error
	defer func() {
		op.End(errors.Join(operationErr, returnErr), attribute.Int("attempt", record.Attempt), attribute.Int("tools_before", record.ToolsBefore), attribute.Int("tools_after", record.ToolsAfter), attribute.Int("tools_added", record.Added), attribute.Int("tools_updated", record.Updated), attribute.Int("tools_removed", record.Removed))
	}()
	syncCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	sequence := s.Health.NextSequence()
	discoveryStarted := time.Now()
	discoveryCtx, discoverySpan := s.Calls.Phase(syncCtx, "mcp.upstream.discover_tools")
	tools, version, err := mcpclient.DiscoverTools(discoveryCtx, server)
	observation.EndPhase(discoverySpan, err)
	healthErr := err
	var directoryErr *mcpclient.DirectoryError
	if errors.As(err, &directoryErr) {
		healthErr = nil
	}
	if observeErr := s.Health.Observe(ctx, server, sequence, "sync", "list_tools", version, discoveryStarted, healthErr); observeErr != nil && !errors.Is(observeErr, repo.ErrHealthSuperseded) && ctx.Err() == nil {
		s.Health.log.Errorw("sync health observation could not be saved", "serverId", server.Id)
	}
	if err == nil {
		err = s.Repo.DB.WithContext(syncCtx).Transaction(func(tx *gorm.DB) error {
			old := []model.Tool{}
			if err := tx.Where("server_id = ?", server.Id).Find(&old).Error; err != nil {
				return err
			}
			byName := make(map[string]model.Tool, len(old))
			for _, t := range old {
				byName[t.Name] = t
			}
			added, updated := 0, 0
			keep := make([]string, 0, len(tools))
			for _, t := range tools {
				b, e := json.Marshal(t)
				if e != nil {
					return e
				}
				keep = append(keep, t.Name)
				if prev, ok := byName[t.Name]; ok {
					if prev.Definition == string(b) {
						continue
					}
					updated++
					if e = tx.Model(&model.Tool{}).Where("id = ?", prev.Id).Update("definition", string(b)).Error; e != nil {
						return e
					}
				} else {
					added++
					row := model.Tool{ServerId: server.Id, Name: t.Name, GatewayName: GatewayName(*server.Namespace, t.Name), Definition: string(b), Enabled: true}
					if e = tx.Create(&row).Error; e != nil {
						return e
					}
				}
			}
			q := tx.Unscoped().Where("server_id = ?", server.Id)
			if len(keep) > 0 {
				q = q.Where("name NOT IN ?", keep)
			}
			if e := q.Delete(&model.Tool{}).Error; e != nil {
				return e
			}
			now := time.Now().UTC()
			if err := tx.Model(&model.Server{}).Where("id = ?", server.Id).Updates(map[string]any{"status": "healthy", "last_error": "", "last_synced_at": now, "protocol_version": version}).Error; err != nil {
				return err
			}
			record.Added, record.Updated, record.Removed, record.ToolsAfter = added, updated, int(before)+added-len(tools), len(tools)
			return tx.Model(record).Updates(map[string]any{"status": "success", "finished_at": now, "duration_ms": now.Sub(record.StartedAt).Milliseconds(), "tools_after": len(tools), "added": added, "updated": updated, "removed": int(before) + added - len(tools)}).Error
		})
	}
	operationErr = err
	if err != nil {
		record.Added, record.Updated, record.Removed, record.ToolsAfter = 0, 0, 0, int(before)
		failureCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		now := time.Now().UTC()
		status := "error"
		if ctx.Err() != nil {
			status = "cancelled"
		}
		// Record completion and server status together; tool changes already rolled back.
		persistErr := s.Repo.DB.WithContext(failureCtx).Transaction(func(tx *gorm.DB) error {
			if e := tx.Model(record).Updates(map[string]any{"status": status, "finished_at": now, "duration_ms": now.Sub(record.StartedAt).Milliseconds(), "error_message": err.Error()}).Error; e != nil {
				return e
			}
			if status == "cancelled" {
				return nil
			}
			return tx.Model(&model.Server{}).Where("id = ?", server.Id).Updates(map[string]any{"status": "error", "last_error": err.Error()}).Error
		})
		if persistErr != nil {
			return errors.Join(err, persistErr)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}

	return nil
}
