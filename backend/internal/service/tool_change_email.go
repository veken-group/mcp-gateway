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
)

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
func sendNotificationEmail(ctx context.Context, cfg infra.ToolChangeEmailCfg, item model.Notification) error {
	cfg.To = item.Recipients
	return sendSMTPEmail(ctx, cfg, item.Subject, item.Body, fmt.Sprintf("notification-%s-%d", item.CreatedAt.Format("20060102150405"), item.Id))
}
func sendSMTPEmail(ctx context.Context, cfg infra.ToolChangeEmailCfg, title, body, messageID string) error {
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
	subject := mime.QEncoding.Encode("utf-8", strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' {
			return ' '
		}
		return r
	}, title))
	headers := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s@%s>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n", from.String(), strings.Join(recipients, ", "), subject, time.Now().Format(time.RFC1123Z), messageID, from.Address[strings.LastIndex(from.Address, "@")+1:])
	if _, err := data.Write([]byte(headers)); err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(body))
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
