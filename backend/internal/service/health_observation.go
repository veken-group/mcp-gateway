package service

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/mcpclient"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

func (h *Health) delay(state *model.ServerHealthState, upstream *mcpclient.UpstreamError) time.Duration {
	d := h.cfg.HealthyInterval
	if state.Status == "unhealthy" && state.RecoverySuccesses > 0 {
		d = h.cfg.RecoveryInterval
	} else if state.ConsecutiveFailures > 0 {
		d = h.cfg.RetryInitial
		for n := 1; n < state.ConsecutiveFailures && d < h.cfg.RetryMax; n++ {
			d = min(d*2, h.cfg.RetryMax)
		}
		if upstream != nil {
			switch upstream.Category {
			case "tls", "configuration", "upstream_auth", "endpoint", "protocol", "method_unsupported":
				d = h.cfg.ConfigurationErrorInterval
			case "rate_limited":
				if upstream.RetryAfter > 0 {
					d = max(h.cfg.RetryInitial, min(upstream.RetryAfter, h.cfg.RetryMax))
				}
			}
		}
	}
	if h.cfg.JitterRatio > 0 {
		d = time.Duration(float64(d) * (1 + (rand.Float64()*2-1)*h.cfg.JitterRatio))
	}
	if upstream != nil && upstream.Category == "rate_limited" && upstream.RetryAfter > 0 {
		d = max(d, max(h.cfg.RetryInitial, min(upstream.RetryAfter, h.cfg.RetryMax)))
	}
	return d
}

// Observe is shared by active probes and directory discovery. Local catalog/DB errors
// must not be passed as upstream failures. A stale observation is discarded atomically.
func (h *Health) Observe(ctx context.Context, server *model.Server, seq uint64, source, method, version string, started time.Time, probeErr error) error {
	if !h.cfg.Enabled || !server.Enabled || !server.HealthCheckEnabled {
		return nil
	}
	if ctx.Err() != nil || errors.Is(probeErr, context.Canceled) {
		return ctx.Err()
	}
	var upstream *mcpclient.UpstreamError
	if probeErr != nil && !errors.As(probeErr, &upstream) {
		return nil
	}
	if upstream != nil && upstream.Category == "cancelled" {
		return nil
	}
	now := time.Now().UTC()
	duration := time.Since(started).Milliseconds()
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	var nextProbe time.Time
	expedite := false
	var transition *model.ServerHealthEvent
	err := h.repo.ApplyHealth(persistCtx, server, seq, func(state *model.ServerHealthState) *model.ServerHealthEvent {
		old := state.Status
		outage := state.UnhealthySince
		firstFailure := state.FirstFailureAt
		if probeErr == nil {
			state.LastHealthyAt = &now
			state.ConsecutiveFailures = 0
			if old == "unhealthy" {
				state.RecoverySuccesses++
				if state.RecoverySuccesses >= h.cfg.RecoveryThreshold {
					state.Status = "healthy"
					state.RecoverySuccesses = 0
					state.UnhealthySince = nil
					state.FirstFailureAt = nil
				}
			} else {
				state.Status = "healthy"
				state.RecoverySuccesses = 0
				state.FirstFailureAt = nil
			}
			state.ErrorCategory = ""
			state.ErrorCode = 0
			state.ErrorMessage = ""
		} else {
			state.ConsecutiveFailures++
			state.RecoverySuccesses = 0
			if state.FirstFailureAt == nil {
				state.FirstFailureAt = &now
			}
			if old == "unhealthy" || state.ConsecutiveFailures >= h.cfg.FailureThreshold {
				state.Status = "unhealthy"
				if state.UnhealthySince == nil {
					state.UnhealthySince = &now
				}
			} else {
				state.Status = "degraded"
			}
			state.ErrorCategory = upstream.Category
			state.ErrorCode = upstream.Code
			state.ErrorMessage = upstream.Message
		}
		next := now.Add(h.delay(state, upstream))
		// A successful sync never postpones the independent probe. Failure or
		// pending recovery may bring it forward to the short retry interval.
		if source == "sync" && state.NextCheckAt != nil && state.NextCheckAt.After(now) {
			if state.Status == "healthy" || state.NextCheckAt.Before(next) {
				next = *state.NextCheckAt
			}
		}
		nextProbe = next
		expedite = state.Status != "healthy"
		fresh := next.Add(h.cfg.Timeout + h.cfg.StaleGrace)
		state.LastCheckedAt = &now
		state.DurationMs = duration
		state.Method = method
		state.ProtocolVersion = version
		state.NextCheckAt = &next
		state.FreshUntil = &fresh
		outcome := "success"
		if probeErr != nil {
			outcome = "failure"
		}
		kind := state.Status
		if old == state.Status {
			kind = "check"
		}
		if old == "unknown" {
			kind = "initial_result"
		} else if old != state.Status && state.Status == "healthy" {
			kind = "recovered"
		}
		eventOutage := state.UnhealthySince
		if eventOutage == nil && outage != nil && state.Status == "healthy" {
			eventOutage = outage
		}
		event := &model.ServerHealthEvent{CheckOutcome: outcome, EventType: kind, Source: source, FromStatus: old, ToStatus: state.Status, OccurredAt: now, DurationMs: duration, ErrorCategory: state.ErrorCategory, ErrorMessage: state.ErrorMessage, UnhealthySince: eventOutage}
		if kind == "recovered" {
			event.RecoveryStartedAt = firstFailure
		}
		if state.Status == "healthy" && outage != nil {
			d := now.Sub(*outage).Milliseconds()
			event.OutageDurationMs = &d
		}
		if old != state.Status {
			transition = event
		}
		return event
	})
	if err == nil && source == "sync" && expedite {
		h.mu.Lock()
		if plan := h.plans[server.Id]; plan != nil && plan.generation == server.HealthGeneration && nextProbe.Before(plan.next) {
			plan.next = nextProbe
		}
		h.mu.Unlock()
	}
	if err == nil && transition != nil {
		h.calls.HealthChanged(ctx, server, transition)
	}
	return err
}
