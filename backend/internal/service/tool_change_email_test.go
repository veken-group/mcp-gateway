package service

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
)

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
	if err := sendNotificationEmail(ctx, cfg, model.Notification{Id: item.Id, CreatedAt: item.DetectedAt, Recipients: cfg.To, Subject: "MCP 工具新版本 " + item.ServerName, Body: toolChangeEmailBody(cfg, item)}); err != nil {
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
