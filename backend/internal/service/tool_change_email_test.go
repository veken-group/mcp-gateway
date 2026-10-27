package service

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"go.uber.org/zap"
)

func TestToolChangeOutboxRetryAndDeduplication(t *testing.T) {
	g := virtualServiceGateway(t)
	g.ChangeEmailEnabled = true
	source := virtualServiceServer(t, g.Repo.DB, "Mail", "mail", true)
	if err := g.Repo.DB.Model(&source).Update("publish_mode", "manual").Error; err != nil {
		t.Fatal(err)
	}
	source = observeTest(t, g, source.Id, catalogTool("x", "v1"))
	source = observeTest(t, g, source.Id, catalogTool("x", "v2"))
	attempts := 0
	m := &ToolChangeMailer{repo: g.Repo, cfg: infra.ToolChangeEmailCfg{Timeout: time.Second}, log: zap.NewNop().Sugar(), send: func(context.Context, infra.ToolChangeEmailCfg, model.ToolCatalogRevision) error {
		attempts++
		if attempts < 2 {
			return errors.New("SMTP unavailable")
		}
		return nil
	}}
	m.deliver(context.Background())
	item := revisionTest(t, g, source.PendingCatalogId)
	if attempts != 1 || item.NotificationStatus != "queued" || item.NotificationAttempts != 1 {
		t.Fatalf("failed attempt not saved: %+v", item)
	}
	m.deliver(context.Background())
	if attempts != 1 {
		t.Fatal("retry cooldown ignored")
	}
	g.Repo.DB.Model(&item).Update("notification_next_at", time.Now().UTC().Add(-time.Second))
	m.deliver(context.Background())
	m.deliver(context.Background())
	item = revisionTest(t, g, item.Id)
	if attempts != 2 || item.NotificationStatus != "sent" || item.NotificationError != "" {
		t.Fatal("mail not delivered exactly once on subsequent polling")
	}
	source = observeTest(t, g, source.Id, catalogTool("x", "v3"))
	m.send = func(context.Context, infra.ToolChangeEmailCfg, model.ToolCatalogRevision) error {
		return errors.New("bad SMTP credentials")
	}
	for i := 0; i < 3; i++ {
		g.Repo.DB.Model(&model.ToolCatalogRevision{}).Where("id=?", source.PendingCatalogId).Update("notification_next_at", time.Now().UTC().Add(-time.Second))
		m.deliver(context.Background())
	}
	failed := revisionTest(t, g, source.PendingCatalogId)
	if failed.NotificationStatus != "failed" || failed.NotificationAttempts != 3 || strings.Contains(failed.NotificationError, "credentials") {
		t.Fatalf("retry bound/error sanitization: %+v", failed)
	}
}
func TestToolChangeSMTPMessage(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	captured := make(chan string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			captured <- ""
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		r := bufio.NewReader(conn)
		_, _ = io.WriteString(conn, "220 localhost test\r\n")
		var body strings.Builder
		data := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if data {
				if line == ".\r\n" {
					data = false
					captured <- body.String()
					_, _ = io.WriteString(conn, "250 accepted\r\n")
				} else {
					body.WriteString(line)
				}
				continue
			}
			switch {
			case strings.HasPrefix(line, "EHLO"):
				_, _ = io.WriteString(conn, "250 localhost\r\n")
			case strings.HasPrefix(line, "DATA"):
				data = true
				_, _ = io.WriteString(conn, "354 send data\r\n")
			case strings.HasPrefix(line, "QUIT"):
				_, _ = io.WriteString(conn, "221 bye\r\n")
				return
			default:
				_, _ = io.WriteString(conn, "250 ok\r\n")
			}
		}
	}()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	n, _ := strconv.Atoi(port)
	cfg := infra.ToolChangeEmailCfg{Host: host, Port: n, Security: "none", From: "MCP <mcp@example.com>", To: []string{"ops@example.com"}, ConsoleURL: "https://console.example.com"}
	changes := model.CatalogDiff([]model.CatalogTool{catalogTool("x", "old")}, []model.CatalogTool{catalogTool("x", "new")})
	item := model.ToolCatalogRevision{Id: 7, ServerName: "测试服务\r\nBcc: forged@example.com", Namespace: "demo", Updated: 1, Changes: changes, DetectedAt: time.Now()}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := sendToolChangeEmail(ctx, cfg, item); err != nil {
		t.Fatal(err)
	}
	select {
	case raw := <-captured:
		msg, err := mail.ReadMessage(strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if msg.Header.Get("Bcc") != "" {
			t.Fatal("header injection")
		}
		encoded, _ := io.ReadAll(msg.Body)
		body, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.ReplaceAll(string(encoded), "\r", ""), "\n", ""))
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{"待手动发布", "/description", "old", "new", "revision=7"} {
			if !strings.Contains(string(body), part) {
				t.Fatalf("email missing %s", part)
			}
		}
	case <-ctx.Done():
		t.Fatal("SMTP message not captured")
	}
}

func TestToolChangeOutboxRecoveryAtRetryLimit(t *testing.T) {
	g := virtualServiceGateway(t)
	for _, row := range []model.ToolCatalogRevision{
		{NotificationStatus: "sending", NotificationAttempts: 1},
		{NotificationStatus: "sending", NotificationAttempts: 3},
		{NotificationStatus: "queued", NotificationAttempts: 3},
	} {
		if err := g.Repo.DB.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	m := &ToolChangeMailer{repo: g.Repo}
	if err := m.recoverInterrupted(context.Background()); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[uint]string{1: "queued", 2: "failed", 3: "failed"} {
		row := revisionTest(t, g, id)
		if row.NotificationStatus != want || row.NotificationError == "" {
			t.Fatalf("recovered item: %+v", row)
		}
	}
}
