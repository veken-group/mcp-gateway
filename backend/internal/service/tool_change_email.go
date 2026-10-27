package service

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const maxToolChangeEmailAttempts = 3

// A durable outbox prevents SMTP latency/errors from participating in directory transactions.
type ToolChangeMailer struct {
	repo *repo.Gateway
	cfg  infra.ToolChangeEmailCfg
	log  *zap.SugaredLogger
	send func(context.Context, infra.ToolChangeEmailCfg, model.ToolCatalogRevision) error
}

func NewToolChangeMailer(r *repo.Gateway, cfg *infra.Cfg, log *zap.SugaredLogger) *ToolChangeMailer {
	return &ToolChangeMailer{repo: r, cfg: cfg.ToolChangeEmail, log: log, send: sendToolChangeEmail}
}
func (m *ToolChangeMailer) Run(ctx context.Context) {
	if !m.cfg.Enabled {
		return
	}
	// A crash after SMTP acceptance can cause redelivery; SMTP has no exactly-once transaction.
	if err := m.recoverInterrupted(ctx); err != nil {
		m.log.Errorw("tool change email recovery failed")
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		m.deliver(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// An interrupted final attempt must not remain queued forever without a retry.
func (m *ToolChangeMailer) recoverInterrupted(ctx context.Context) error {
	return m.repo.DB.WithContext(ctx).Model(&model.ToolCatalogRevision{}).
		Where("notification_status='sending' OR (notification_status='queued' AND notification_attempts>=?)", maxToolChangeEmailAttempts).Updates(map[string]any{
		"notification_status": gorm.Expr("CASE WHEN notification_attempts >= ? THEN 'failed' ELSE 'queued' END", maxToolChangeEmailAttempts),
		"notification_error":  "邮件发送中断，请检查 SMTP 服务与配置",
	}).Error
}
func (m *ToolChangeMailer) deliver(ctx context.Context) {
	var items []model.ToolCatalogRevision
	if err := m.repo.DB.WithContext(ctx).Where("notification_status='queued' AND notification_attempts<? AND notification_next_at<=?", maxToolChangeEmailAttempts, time.Now().UTC()).Order("id").Limit(10).Find(&items).Error; err != nil {
		if ctx.Err() == nil {
			m.log.Errorw("tool change email queue read failed")
		}
		return
	}
	for _, item := range items {
		if ctx.Err() != nil {
			return
		}
		claim := m.repo.DB.WithContext(ctx).Model(&model.ToolCatalogRevision{}).Where("id=? AND notification_status='queued'", item.Id).Updates(map[string]any{"notification_status": "sending", "notification_attempts": item.NotificationAttempts + 1})
		if claim.Error != nil || claim.RowsAffected != 1 {
			continue
		}
		sendCtx, cancel := context.WithTimeout(ctx, m.cfg.Timeout)
		err := m.send(sendCtx, m.cfg, item)
		cancel()
		status, message := "sent", ""
		if err != nil {
			status = "queued"
			message = "邮件发送失败，请检查 SMTP 服务与配置"
			if item.NotificationAttempts+1 >= maxToolChangeEmailAttempts {
				status = "failed"
			}
			m.log.Warnw("tool change email delivery failed", "revisionId", item.Id, "attempt", item.NotificationAttempts+1)
		}
		finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		result := m.repo.DB.WithContext(finishCtx).Model(&model.ToolCatalogRevision{}).Where("id=? AND notification_status='sending'", item.Id).Updates(map[string]any{"notification_status": status, "notification_error": message, "notification_next_at": time.Now().UTC().Add(time.Minute)})
		finishCancel()
		if result.Error != nil {
			m.log.Errorw("tool change email status save failed", "revisionId", item.Id)
		}
	}
}
func mailValue(value []byte) string {
	text := []rune(string(value))
	if len(text) > 4096 {
		return string(text[:4096]) + "…（已截断，完整内容见后台）"
	}
	return string(value)
}
func notificationPublicationLabel(published bool) string {
	if published {
		return "已自动发布"
	}
	return "待手动发布"
}
func toolChangeEmailBody(cfg infra.ToolChangeEmailCfg, item model.ToolCatalogRevision) string {
	state := notificationPublicationLabel(item.NotificationPublished)
	var b strings.Builder
	fmt.Fprintf(&b, "MCP 工具目录变更\r\n\r\n服务：%s（%s）\r\n发现时间：%s\r\n发现时状态：%s\r\n变更记录：#%d\r\n新增 %d / 修改 %d / 删除 %d\r\n\r\n", item.ServerName, item.Namespace, item.DetectedAt.In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02 15:04:05 +08:00"), state, item.Id, item.Added, item.Updated, item.Removed)
	labels := map[string]string{"added": "新增", "modified": "修改", "removed": "删除"}
	const maxBody = 512 << 10
	for _, change := range item.Changes {
		fmt.Fprintf(&b, "[%s] %s\r\n", labels[change.Kind], change.Name)
		for _, field := range change.Fields {
			before, after := mailValue(field.Before), mailValue(field.After)
			if before == "" {
				before = "（不存在）"
			}
			if after == "" {
				after = "（不存在）"
			}
			fmt.Fprintf(&b, "  %s\r\n  旧：%s\r\n  新：%s\r\n", field.Path, before, after)
			if b.Len() > maxBody {
				break
			}
		}
		b.WriteString("\r\n")
		if b.Len() > maxBody {
			b.WriteString("邮件差异过长，完整内容请在后台查看。\r\n")
			break
		}
	}
	if cfg.ConsoleURL != "" {
		fmt.Fprintf(&b, "查看完整差异：%s/tool-changes?revision=%d\r\n", strings.TrimRight(cfg.ConsoleURL, "/"), item.Id)
	}
	b.WriteString("\r\n工具目录发布仅控制网关定义，上游实际能力可能已经变化。\r\n")
	return b.String()
}
func sendToolChangeEmail(ctx context.Context, cfg infra.ToolChangeEmailCfg, item model.ToolCatalogRevision) error {
	address := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	defer conn.Close()
	rawConn := conn
	stop := context.AfterFunc(ctx, func() { _ = rawConn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	tlsCfg := &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}
	if cfg.Security == "tls" {
		secure := tls.Client(conn, tlsCfg)
		if err := secure.HandshakeContext(ctx); err != nil {
			return err
		}
		conn = secure
	}
	client, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		return err
	}
	defer client.Close()
	if cfg.Security == "starttls" {
		if err := client.StartTLS(tlsCfg); err != nil {
			return err
		}
	}
	if cfg.Username != "" {
		if err := client.Auth(smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)); err != nil {
			return err
		}
	}
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return err
	}
	if err := client.Mail(from.Address); err != nil {
		return err
	}
	recipients := []string{}
	for _, raw := range cfg.To {
		to, err := mail.ParseAddress(raw)
		if err != nil {
			return err
		}
		if err := client.Rcpt(to.Address); err != nil {
			return err
		}
		recipients = append(recipients, to.String())
	}
	data, err := client.Data()
	if err != nil {
		return err
	}
	state := notificationPublicationLabel(item.NotificationPublished)
	subject := mime.QEncoding.Encode("utf-8", fmt.Sprintf("[MCP 工具变更][%s] %s +%d ~%d -%d", state, strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return ' '
		}
		return r
	}, item.ServerName), item.Added, item.Updated, item.Removed))
	headers := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <tool-change-%s-%d@%s>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n", from.String(), strings.Join(recipients, ", "), subject, time.Now().Format(time.RFC1123Z), item.DetectedAt.Format("20060102150405"), item.Id, from.Address[strings.LastIndex(from.Address, "@")+1:])
	if _, err := data.Write([]byte(headers)); err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(toolChangeEmailBody(cfg, item)))
	for len(encoded) > 0 {
		n := min(76, len(encoded))
		if _, err := data.Write([]byte(encoded[:n] + "\r\n")); err != nil {
			return err
		}
		encoded = encoded[n:]
	}
	if err := data.Close(); err != nil {
		return err
	}
	// A failed QUIT after DATA acceptance must not trigger duplicate delivery.
	_ = client.Quit()
	return nil
}
