package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
)

var notificationLabels = map[string]string{"health": "健康异常", "sync": "同步失败", "circuit": "熔断开启", "queue": "持续排队", "toolChange": "工具新版本"}

func (g *Gateway) initializeNotifications(ctx context.Context, cfg infra.ToolChangeEmailCfg) error {
	return g.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		setting := model.NotificationSetting{Scope: "global", Version: 1, Policy: model.DefaultNotificationPolicy(cfg.Enabled && len(cfg.To) > 0, cfg.To)}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&setting).Error; err != nil {
			return err
		}
		// A file recipient configured after the first boot may fill an untouched
		// empty default, but must never overwrite an address edited in the UI.
		if len(cfg.To) > 0 {
			var global model.NotificationSetting
			if err := tx.First(&global, "scope=?", "global").Error; err != nil {
				return err
			}
			if !global.RecipientsEdited && (global.Policy.Recipients == nil || len(*global.Policy.Recipients) == 0) {
				recipients := append([]string{}, cfg.To...)
				global.Policy.Recipients = &recipients
				if err := tx.Model(&model.NotificationSetting{}).Where("scope=? AND version=?", "global", global.Version).Updates(map[string]any{"policy": policyJSON(global.Policy), "version": global.Version + 1, "updated_at": time.Now().UTC()}).Error; err != nil {
					return err
				}
			}
		}
		since := g.processStartedAt
		if since.IsZero() {
			since = time.Now().UTC()
		}
		for _, stream := range []string{"health", "circuit", "sync"} {
			cursor := model.NotificationCursor{Stream: stream, Since: since}
			table := "mcp_server_health_events"
			if stream == "circuit" {
				table = "mcp_circuit_events"
			}
			if stream != "sync" {
				if err := tx.Table(table).Where("occurred_at < ?", since).Select("COALESCE(MAX(id),0)").Scan(&cursor.LastID).Error; err != nil {
					return err
				}
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&cursor).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

type NotificationWorker struct {
	gateway         *Gateway
	cfg             infra.ToolChangeEmailCfg
	maxSyncAttempts int
	log             *zap.SugaredLogger
	now             func() time.Time
	send            func(context.Context, infra.ToolChangeEmailCfg, model.Notification) error
}

func NewNotificationWorker(g *Gateway, cfg *infra.Cfg, log *zap.SugaredLogger) *NotificationWorker {
	return &NotificationWorker{gateway: g, cfg: cfg.ToolChangeEmail, maxSyncAttempts: cfg.ToolSync.MaxAttempts, log: log, now: func() time.Time { return time.Now().UTC() }, send: sendNotificationEmail}
}
func (n *NotificationWorker) Run(ctx context.Context) {
	if err := n.recover(ctx); err != nil {
		n.log.Errorw("notification recovery failed", "error", err)
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		if err := n.collect(ctx); err != nil && ctx.Err() == nil {
			n.log.Errorw("notification observation failed", "error", err)
		}
		if err := n.deliver(ctx); err != nil && ctx.Err() == nil {
			n.log.Errorw("notification delivery state failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (n *NotificationWorker) recover(ctx context.Context) error {
	return n.gateway.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Notification{}).Where("status='sending' OR (status='queued' AND attempts>=3)").Updates(map[string]any{"status": gorm.Expr("CASE WHEN attempts>=3 THEN 'failed' ELSE 'queued' END"), "error": "邮件发送中断，请检查 SMTP 服务与配置"}).Error; err != nil {
			return err
		}
		var revisions []model.Notification
		if err := tx.Where("revision_id>0 AND status IN ('queued','failed')").Find(&revisions).Error; err != nil {
			return err
		}
		for _, row := range revisions {
			if err := syncRevisionNotification(tx, row); err != nil {
				return err
			}
		}
		// Queue and breaker state belong to one process. Restart is not proof of recovery.
		var states []model.AlertState
		if err := tx.Where("kind IN ('queue','circuit') AND status IN ('active','pending')").Find(&states).Error; err != nil {
			return err
		}
		for _, state := range states {
			state.Status = "interrupted"
			state.ClearSince = nil
			if err := tx.Save(&state).Error; err != nil {
				return err
			}
			if err := cancelAlertMail(tx, state); err != nil {
				return err
			}
		}
		return nil
	})
}
func cancelAlertMail(tx *gorm.DB, state model.AlertState) error {
	return tx.Model(&model.Notification{}).Where("alert_key=? AND generation=? AND phase IN ('alert','reminder') AND status='queued'", state.Key, state.Generation).Updates(map[string]any{"status": "cancelled", "error": "问题已结束或观察中断，取消尚未发送的告警"}).Error
}
func notificationAllowed(p model.NotificationPolicy, kind string) bool {
	if !*p.Enabled {
		return false
	}
	flags := map[string]*bool{"health": p.Health, "sync": p.Sync, "circuit": p.Circuit, "queue": p.Queue, "toolChange": p.ToolChange}
	return flags[kind] != nil && *flags[kind]
}

// Apply the same eligibility rules when creating and claiming mail tasks.
func notificationDisabledReason(p model.NotificationPolicy, kind, phase string, smtpEnabled bool) string {
	switch {
	case !notificationAllowed(p, kind) || (phase == "recovery" && !*p.Recovery):
		return "通知规则已关闭"
	case !smtpEnabled:
		return "SMTP 未启用"
	case len(*p.Recipients) == 0:
		return "未配置收件人"
	default:
		return ""
	}
}

func (n *NotificationWorker) enqueue(tx *gorm.DB, state *model.AlertState, phase string, at time.Time, p model.NotificationPolicy) error {
	reason := notificationDisabledReason(p, state.Kind, phase, n.cfg.Enabled)
	status := "queued"
	if reason != "" {
		status = "disabled"
	}
	label := notificationLabels[state.Kind]
	title := "告警"
	if phase == "recovery" {
		title = "恢复"
	}
	if phase == "reminder" {
		title = "持续异常"
	}
	body := fmt.Sprintf("MCP %s通知\r\n\r\n对象：%s（%s）\r\n类型：%s\r\n状态：%s\r\n发生时间：%s\r\n问题开始：%s\r\n%s\r\n", title, state.Name, state.Scope, label, title, beijingMailTime(at), beijingMailTime(state.StartedAt), state.Summary)
	if n.cfg.ConsoleURL != "" {
		body += "\r\n查看告警与通知：" + strings.TrimRight(n.cfg.ConsoleURL, "/") + "/notifications\r\n"
	}
	dedupe := fmt.Sprintf("%s:%d:%s", state.Key, state.Generation, phase)
	if phase == "reminder" {
		dedupe += ":" + at.Format(time.RFC3339Nano)
	}
	row := model.Notification{DedupeKey: dedupe, AlertKey: state.Key, Generation: state.Generation, Scope: state.Scope, Name: state.Name, Kind: state.Kind, Phase: phase, Subject: fmt.Sprintf("[MCP %s][%s] %s", title, label, state.Name), Body: body, Recipients: *p.Recipients, Status: status, Error: reason, CreatedAt: at, NextAt: at}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return err
	}
	state.LastQueuedAt = &at
	return nil
}
func beijingMailTime(at time.Time) string {
	return at.In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02 15:04:05 +08:00")
}

// The observation and the mail task are committed together, independently of SMTP.
func (n *NotificationWorker) observe(tx *gorm.DB, scope, name, kind string, bad bool, at time.Time, summary string) error {
	key := scope + ":" + kind
	var state model.AlertState
	err := tx.First(&state, "key=?", key).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	p, errPolicy := repo.NotificationPolicy(tx, scope)
	if errPolicy != nil {
		return errPolicy
	}
	if bad {
		fresh := errors.Is(err, gorm.ErrRecordNotFound) || (state.Status != "active" && state.Status != "pending")
		if fresh {
			// A delayed recovery email must not claim that a newly reopened issue is healthy.
			if err := tx.Model(&model.Notification{}).Where("alert_key=? AND phase='recovery' AND status='queued'", key).Updates(map[string]any{"status": "cancelled", "error": "问题再次发生，取消尚未发送的恢复通知"}).Error; err != nil {
				return err
			}
			state = model.AlertState{Key: key, Scope: scope, Kind: kind, Name: name, Status: "pending", Generation: state.Generation + 1, StartedAt: at, LastQueuedAt: state.LastQueuedAt, RunID: n.gateway.Repo.HealthRunId}
		}
		state.Name = name
		state.ClearSince = nil
		state.Summary = summary
		if kind != "queue" || at.Sub(state.StartedAt) >= time.Duration(*p.QueueSeconds)*time.Second {
			if state.Status == "pending" {
				state.Status = "active"
				// Keep the cooldown across quick episodes so flapping does not flood recipients.
				if state.LastQueuedAt == nil || at.Sub(*state.LastQueuedAt) >= time.Duration(*p.RepeatSeconds)*time.Second {
					if err := n.enqueue(tx, &state, "alert", at, p); err != nil {
						return err
					}
				}
			}
		}
	} else {
		if errors.Is(err, gorm.ErrRecordNotFound) || (state.Status != "active" && state.Status != "pending") {
			return nil
		}
		delay := time.Duration(0)
		if kind == "queue" || kind == "circuit" {
			delay = time.Duration(*p.RecoverySeconds) * time.Second
		}
		if state.ClearSince == nil {
			state.ClearSince = &at
		}
		if at.Sub(*state.ClearSince) < delay {
			return tx.Save(&state).Error
		}
		state.Status = "resolved"
		state.Summary = summary
		state.ResolvedAt = &at
		if err := cancelAlertMail(tx, state); err != nil {
			return err
		}
		var sent int64
		if err := tx.Model(&model.Notification{}).Where("alert_key=? AND generation=? AND phase IN ('alert','reminder') AND status='sent'", state.Key, state.Generation).Count(&sent).Error; err != nil {
			return err
		}
		if sent > 0 {
			if err := n.enqueue(tx, &state, "recovery", at, p); err != nil {
				return err
			}
		}
	}
	return tx.Save(&state).Error
}
func (n *NotificationWorker) collect(ctx context.Context) error {
	g := n.gateway
	g.initProtection()
	return g.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var healthCursor, circuitCursor, syncCursor model.NotificationCursor
		for stream, target := range map[string]*model.NotificationCursor{"health": &healthCursor, "circuit": &circuitCursor, "sync": &syncCursor} {
			if err := tx.First(target, "stream=?", stream).Error; err != nil {
				return err
			}
		}
		var health []model.ServerHealthEvent
		if err := tx.Where("id>?", healthCursor.LastID).Order("id").Limit(500).Find(&health).Error; err != nil {
			return err
		}
		for _, e := range health {
			var server model.Server
			err := tx.First(&server, e.ServerId).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err == nil && server.Enabled && server.HealthCheckEnabled && server.HealthGeneration == e.HealthGeneration {
				if e.ToStatus == "unhealthy" || e.EventType == "recovered" || e.ToStatus == "healthy" {
					summary := "健康探测连续失败；详情见健康检查记录"
					if e.ToStatus == "healthy" {
						summary = "健康检查连续成功，已确认恢复；详情见健康检查记录"
					}
					if err := n.observe(tx, repo.ScopeKey("server", e.ServerId), e.ServerName, "health", e.ToStatus == "unhealthy", e.OccurredAt, summary); err != nil {
						return err
					}
				}
			}
			healthCursor.LastID = e.Id
		}
		if err := tx.Save(&healthCursor).Error; err != nil {
			return err
		}
		var circuits []model.CircuitEvent
		if err := tx.Where("id>?", circuitCursor.LastID).Order("id").Limit(500).Find(&circuits).Error; err != nil {
			return err
		}
		for _, e := range circuits {
			if e.RunId == g.Repo.HealthRunId && (e.Kind == "opened" || e.Kind == "recovered") {
				var server model.Server
				err := tx.First(&server, e.ServerId).Error
				if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				if err == nil && server.Enabled {
					if err := n.observe(tx, repo.ScopeKey("server", e.ServerId), e.ServerName, "circuit", e.Kind == "opened", e.OccurredAt, "连续连接失败或执行超时触发熔断，等待试调用确认恢复"); err != nil {
						return err
					}
				}
			}
			circuitCursor.LastID = e.Id
		}
		if err := tx.Save(&circuitCursor).Error; err != nil {
			return err
		}
		// Completion order may differ from ID order; a receipt avoids losing late completions.
		var syncs []model.ToolSyncRecord
		if err := tx.Where("finished_at>=? AND status IN ('success','failed','error') AND NOT EXISTS (SELECT 1 FROM mcp_notification_receipts WHERE key='sync:'||CAST(mcp_tool_sync_records.id AS TEXT))", syncCursor.Since).Order("finished_at,id").Limit(500).Find(&syncs).Error; err != nil {
			return err
		}
		for _, e := range syncs {
			final := e.Trigger != "scheduled" || e.Attempt >= n.maxSyncAttempts || e.Status == "success"
			if final {
				var server model.Server
				err := tx.First(&server, e.ServerId).Error
				if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				if err == nil && server.Enabled {
					summary := "工具目录同步失败，已保留最近成功目录；详情见同步记录"
					if e.Status == "success" {
						summary = "工具目录已成功同步，确认恢复；详情见同步记录"
					}
					if err := n.observe(tx, repo.ScopeKey("server", e.ServerId), e.ServerName, "sync", e.Status != "success", *e.FinishedAt, summary); err != nil {
						return err
					}
				}
			}
			if err := tx.Create(&model.NotificationReceipt{Key: fmt.Sprintf("sync:%d", e.Id)}).Error; err != nil {
				return err
			}
		}
		if err := n.importToolChanges(tx); err != nil {
			return err
		}
		return n.sampleAndRemind(tx, n.now())
	})
}
func (n *NotificationWorker) importToolChanges(tx *gorm.DB) error {
	var changes []model.ToolCatalogRevision
	if err := tx.Where("notification_status IN ('queued','sending','sent','failed','disabled') AND NOT EXISTS (SELECT 1 FROM mcp_notifications WHERE revision_id=mcp_tool_catalog_revisions.id)").Order("id").Limit(100).Find(&changes).Error; err != nil {
		return err
	}
	for _, e := range changes {
		scope := repo.ScopeKey("server", e.ServerId)
		p, err := repo.NotificationPolicy(tx, scope)
		if err != nil {
			return err
		}
		reason := notificationDisabledReason(p, "toolChange", "change", n.cfg.Enabled)
		status := "queued"
		if reason != "" {
			status = "disabled"
		}
		if e.NotificationStatus == "disabled" {
			status, reason = "disabled", "发现时通知未启用，不补发历史邮件"
		}
		if e.NotificationStatus == "sent" {
			status, reason = "sent", ""
		}
		if e.NotificationStatus == "failed" {
			status, reason = "failed", "邮件发送失败，请检查 SMTP 服务与配置"
		}
		if e.NotificationAttempts >= 3 && (e.NotificationStatus == "queued" || e.NotificationStatus == "sending") {
			status, reason = "failed", "邮件发送中断，已达到重试上限"
		}
		row := model.Notification{DedupeKey: fmt.Sprintf("revision:%d", e.Id), Scope: scope, Name: e.ServerName, Kind: "toolChange", Phase: "change", Subject: fmt.Sprintf("[MCP 工具新版本][%s] %s +%d ~%d -%d", notificationPublicationLabel(e.NotificationPublished), e.ServerName, e.Added, e.Updated, e.Removed), Body: toolChangeEmailBody(n.cfg, e), Recipients: *p.Recipients, Status: status, Error: reason, Attempts: e.NotificationAttempts, CreatedAt: e.DetectedAt, NextAt: e.NotificationNextAt, RevisionId: e.Id}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if err := syncRevisionNotification(tx, row); err != nil {
			return err
		}
	}
	return nil
}
func (n *NotificationWorker) sampleAndRemind(tx *gorm.DB, at time.Time) error {
	g := n.gateway
	var servers []model.Server
	var virtuals []model.VirtualMCP
	if err := tx.Find(&servers).Error; err != nil {
		return err
	}
	if err := tx.Find(&virtuals).Error; err != nil {
		return err
	}
	live := map[string]bool{}
	healthEnabled := map[string]bool{}
	for _, s := range servers {
		scope := repo.ScopeKey("server", s.Id)
		live[scope] = s.Enabled
		healthEnabled[scope] = s.HealthCheckEnabled
		if !s.Enabled {
			continue
		}
		_, queued := g.limiter.Snapshot(scope)
		summary := fmt.Sprintf("当前有 %d 个请求排队，持续存在排队", queued)
		if queued == 0 {
			summary = "排队已持续清空，确认恢复"
		}
		if err := n.observe(tx, scope, *s.Name, "queue", queued > 0, at, summary); err != nil {
			return err
		}
		// A cooldown expiry alone never closes a circuit.
		circuit, _ := g.breakers.Snapshot(s.Id)
		if circuit == "closed" {
			if err := n.observe(tx, scope, *s.Name, "circuit", false, at, "试调用已成功，熔断已关闭"); err != nil {
				return err
			}
		}
	}
	for _, v := range virtuals {
		scope := repo.ScopeKey("virtual", v.Id)
		live[scope] = v.Enabled
		if !v.Enabled {
			continue
		}
		_, queued := g.limiter.Snapshot(scope)
		summary := fmt.Sprintf("当前入口有 %d 个请求排队，持续存在排队", queued)
		if queued == 0 {
			summary = "当前入口排队已持续清空，确认恢复"
		}
		if err := n.observe(tx, scope, v.Name, "queue", queued > 0, at, summary); err != nil {
			return err
		}
	}
	var states []model.AlertState
	if err := tx.Where("status IN ('active','pending')").Find(&states).Error; err != nil {
		return err
	}
	for _, state := range states {
		if !live[state.Scope] || (state.Kind == "health" && !healthEnabled[state.Scope]) {
			state.Status = "interrupted"
			state.ClearSince = nil
			if err := cancelAlertMail(tx, state); err != nil {
				return err
			}
			if err := tx.Save(&state).Error; err != nil {
				return err
			}
			continue
		}
		if state.Status != "active" || state.ClearSince != nil {
			continue
		}
		// Historical unhealthy data after a restart is not current evidence.
		if state.Kind == "health" {
			var h model.ServerHealthState
			id := strings.TrimPrefix(state.Scope, "server:")
			err := tx.First(&h, "server_id=?", id).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if h.MonitorRunId != g.Repo.HealthRunId || h.Status != "unhealthy" {
				continue
			}
		}
		p, err := repo.NotificationPolicy(tx, state.Scope)
		if err != nil {
			return err
		}
		if !notificationAllowed(p, state.Kind) {
			continue
		}
		if state.LastQueuedAt == nil || at.Sub(*state.LastQueuedAt) >= time.Duration(*p.RepeatSeconds)*time.Second {
			// One pending delivery per incident; SMTP retries must not create reminder backlogs.
			var pending int64
			if err := tx.Model(&model.Notification{}).Where("alert_key=? AND generation=? AND status IN ('queued','sending')", state.Key, state.Generation).Count(&pending).Error; err != nil {
				return err
			}
			if pending > 0 {
				continue
			}
			if err := n.enqueue(tx, &state, "reminder", at, p); err != nil {
				return err
			}
			if err := tx.Save(&state).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
func syncRevisionNotification(tx *gorm.DB, row model.Notification) error {
	if row.RevisionId == 0 {
		return nil
	}
	return tx.Model(&model.ToolCatalogRevision{}).Where("id=?", row.RevisionId).Updates(map[string]any{"notification_status": row.Status, "notification_attempts": row.Attempts, "notification_error": row.Error, "notification_next_at": row.NextAt}).Error
}
func (n *NotificationWorker) deliver(ctx context.Context) error {
	if !n.cfg.Enabled {
		return nil
	}
	var rows []model.Notification
	if err := n.gateway.Repo.DB.WithContext(ctx).Where("status='queued' AND next_at<=? AND attempts<3", n.now()).Order("id").Limit(10).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Read the latest policy just before delivery so disabling a channel also stops queued mail.
		err := n.gateway.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			p, err := repo.NotificationPolicy(tx, row.Scope)
			if err != nil {
				return err
			}
			row.Status = "sending"
			row.Error = ""
			if reason := notificationDisabledReason(p, row.Kind, row.Phase, n.cfg.Enabled); reason != "" {
				row.Status = "disabled"
				row.Error = reason
			}
			row.Recipients = *p.Recipients
			if row.Status == "sending" {
				row.Attempts++
			}
			result := tx.Model(&model.Notification{}).Where("id=? AND status='queued'", row.Id).Updates(map[string]any{"status": row.Status, "attempts": row.Attempts, "error": row.Error, "recipients": recipientsJSON(row.Recipients)})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				row.Status = "unclaimed"
				return nil
			}
			return syncRevisionNotification(tx, row)
		})
		if err != nil {
			return err
		}
		if row.Status != "sending" {
			continue
		}
		sendCtx, cancel := context.WithTimeout(ctx, n.cfg.Timeout)
		err = n.send(sendCtx, n.cfg, row)
		cancel()
		row.Status = "sent"
		row.Error = ""
		at := n.now()
		row.SentAt = &at
		if err != nil {
			row.Status = "queued"
			row.SentAt = nil
			row.Error = "邮件发送失败，请检查 SMTP 服务与配置"
			if row.Attempts >= 3 {
				row.Status = "failed"
			}
			n.log.Warnw("notification email failed", "notificationId", row.Id, "attempt", row.Attempts)
		}
		row.NextAt = at.Add(time.Minute)
		finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		saveErr := n.gateway.Repo.DB.WithContext(finishCtx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
			if row.Status == "sent" && (row.Phase == "alert" || row.Phase == "reminder") {
				if err := tx.Model(&model.AlertState{}).Where("key=? AND generation=?", row.AlertKey, row.Generation).Update("last_queued_at", at).Error; err != nil {
					return err
				}
			}
			return syncRevisionNotification(tx, row)
		})
		finishCancel()
		if saveErr != nil {
			return saveErr
		}
	}
	return nil
}

func recipientsJSON(v []string) string { raw, _ := json.Marshal(v); return string(raw) }
