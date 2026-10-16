package service

import (
	"context"
	"errors"
	"math/rand/v2"
	"sort"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/model"
)

func (h *Health) Run(ctx context.Context) {
	defer func() { h.mu.Lock(); h.closed = true; h.cancel(); h.mu.Unlock(); h.wg.Wait() }()
	if !h.cfg.Enabled {
		<-ctx.Done()
		return
	}
	h.refreshPlans(ctx)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	scan := time.NewTicker(30 * time.Second)
	defer scan.Stop()
	clean := time.NewTicker(time.Minute)
	defer clean.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.wake:
			h.refreshPlans(ctx)
		case <-scan.C:
			h.refreshPlans(ctx)
		case <-clean.C:
			if err := h.repo.CleanHealthEvents(ctx, time.Now().UTC().AddDate(0, 0, -h.cfg.EventRetentionDays)); err != nil && ctx.Err() == nil {
				h.log.Errorw("health event cleanup failed")
			}
		case now := <-tick.C:
			h.mu.Lock()
			ids := make([]uint, 0, len(h.plans))
			for id, p := range h.plans {
				if !p.next.After(now) && h.flights[id] == nil {
					ids = append(ids, id)
				}
			}
			sort.Slice(ids, func(i, j int) bool { return h.plans[ids[i]].next.Before(h.plans[ids[j]].next) })
			h.mu.Unlock()
			for _, id := range ids {
				if ctx.Err() != nil {
					return
				}
				if _, _, err := h.start(ctx, id, false); errors.Is(err, ErrHealthBusy) {
					break
				}
			}
		}
	}
}

func (h *Health) refreshPlans(ctx context.Context) {
	var servers []model.Server
	// Include disabled servers to cancel probes when settings change.
	if err := h.repo.DB.WithContext(ctx).Select("id,enabled,health_check_enabled,health_generation").Find(&servers).Error; err != nil {
		if ctx.Err() == nil {
			h.log.Errorw("health schedule refresh failed")
		}
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	present := make(map[uint]bool, len(servers))
	for _, server := range servers {
		if !server.Enabled || !server.HealthCheckEnabled {
			continue
		}
		present[server.Id] = true
		p := h.plans[server.Id]
		if p == nil || p.generation != server.HealthGeneration {
			spread := time.Duration(rand.Float64() * float64(h.cfg.StartupSpread))
			h.plans[server.Id] = &healthPlan{generation: server.HealthGeneration, next: time.Now().Add(spread)}
			if f := h.flights[server.Id]; f != nil {
				f.cancel()
			}
		}
	}
	for id := range h.plans {
		if !present[id] {
			delete(h.plans, id)
			if f := h.flights[id]; f != nil {
				f.cancel()
			}
		}
	}
}
