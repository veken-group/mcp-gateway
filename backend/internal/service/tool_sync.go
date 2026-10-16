package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type ToolSyncScheduler struct {
	gateway *Gateway
	config  *infra.ToolSyncCfg
	log     *zap.SugaredLogger
}

func NewToolSyncScheduler(gateway *Gateway, config *infra.ToolSyncCfg, log *zap.SugaredLogger) *ToolSyncScheduler {
	return &ToolSyncScheduler{gateway: gateway, config: config, log: log}
}

// Fixed interval, independent of host timezone. The first run is after one interval.
func (s *ToolSyncScheduler) Run(ctx context.Context) {
	if !s.config.Enabled {
		return
	}
	timer := time.NewTimer(s.config.Interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case scheduled := <-timer.C:
			s.syncRound(ctx, scheduled.UTC().Format(time.RFC3339Nano))
			timer.Reset(s.config.Interval)
		}
	}
}

func (s *ToolSyncScheduler) syncScheduled(ctx context.Context, id uint, round string, attempt int) (*model.Server, error) {
	// Wait for manual writes instead of dropping this sync round; cancellation
	// remains responsive even when an upstream request holds the mutex.
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for !s.gateway.mu.TryLock() {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
	defer s.gateway.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	done, err := s.gateway.Repo.ScheduledSyncSucceeded(ctx, id, round)
	if err != nil {
		return nil, err
	}
	if done {
		return nil, nil
	}
	server, err := s.gateway.Repo.Server(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !server.Enabled {
		return nil, nil
	}
	key := fmt.Sprintf("%d:%s:%d", id, round, attempt)
	record := &model.ToolSyncRecord{Trigger: "scheduled", ScheduledDay: time.Now().UTC().Format("2006-01-02"), Attempt: attempt, ScheduleKey: &key}
	if err := s.gateway.syncLocked(ctx, server, record); err != nil {
		return nil, err
	}
	return s.gateway.getView(ctx, id)
}

func (s *ToolSyncScheduler) syncRound(ctx context.Context, round string) {
	pending, err := s.gateway.Repo.EnabledServerIDs(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Errorw("automatic tool sync could not list servers", "error", err)
		}
		return
	}
	for attempt := 1; attempt <= s.config.MaxAttempts && len(pending) > 0; attempt++ {
		failed := make([]uint, 0)
		for _, id := range pending {
			if ctx.Err() != nil {
				return
			}
			server, err := s.syncScheduled(ctx, id, round, attempt)
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, ErrNotFound) || errors.Is(err, errSyncAttemptRecorded) {
				continue
			}
			if err != nil || (server != nil && server.Status == "error") {
				failed = append(failed, id)
				cause := err
				if cause == nil {
					cause = errors.New(server.LastError)
				}
				s.log.Warnw("automatic tool sync attempt failed", "serverId", id, "attempt", attempt, "error", cause)
			}
		}
		pending = failed
		if len(pending) > 0 && attempt < s.config.MaxAttempts {
			timer := time.NewTimer(s.config.RetryDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}
