package service

import (
	"context"
	"errors"
	"github.com/veken/veken-mcp-gateway/internal/base/infra"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"
)

func testNotifier(t *testing.T) (*NotificationWorker, *time.Time) {
	t.Helper()
	g := virtualServiceGateway(t)
	g.NotificationSMTPEnabled = true
	at := time.Now().UTC()
	g.processStartedAt = at
	cfg := infra.ToolChangeEmailCfg{Enabled: true, To: []string{"ops@example.com"}, Timeout: time.Second}
	if err := g.initializeNotifications(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	n := &NotificationWorker{gateway: g, cfg: cfg, maxSyncAttempts: 3, log: zap.NewNop().Sugar(), now: func() time.Time { return at }, send: func(context.Context, infra.ToolChangeEmailCfg, model.Notification) error { return nil }}
	return n, &at
}
func notificationRows(t *testing.T, n *NotificationWorker) []model.Notification {
	t.Helper()
	var rows []model.Notification
	if err := n.gateway.Repo.DB.Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}
func observed(t *testing.T, n *NotificationWorker, scope, kind string, bad bool, at time.Time) {
	t.Helper()
	if err := n.gateway.Repo.DB.Transaction(func(tx *gorm.DB) error { return n.observe(tx, scope, "Demo", kind, bad, at, "test") }); err != nil {
		t.Fatal(err)
	}
}
func TestUnifiedToolChangeRetryAndDedup(t *testing.T) {
	n, at := testNotifier(t)
	g := n.gateway
	source := virtualServiceServer(t, g.Repo.DB, "Mail", "mail", true)
	source = observeTest(t, g, source.Id, catalogTool("x", "v1"))
	source = observeTest(t, g, source.Id, catalogTool("x", "v2"))
	attempts := 0
	n.send = func(context.Context, infra.ToolChangeEmailCfg, model.Notification) error {
		attempts++
		if attempts == 1 {
			return errors.New("secret SMTP failure")
		}
		return nil
	}
	for i := 0; i < 2; i++ {
		if err := n.collect(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if rows := notificationRows(t, n); len(rows) != 1 || rows[0].RevisionId != source.LatestCatalogId {
		t.Fatalf("unified dedup: %+v", rows)
	}
	if err := n.deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := n.deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rows := notificationRows(t, n); attempts != 1 || rows[0].Attempts != 1 || rows[0].Status != "queued" || strings.Contains(rows[0].Error, "secret") {
		t.Fatalf("retry: %+v", rows)
	}
	*at = at.Add(time.Minute)
	if err := n.deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rows := notificationRows(t, n); attempts != 2 || rows[0].Status != "sent" || rows[0].SentAt == nil {
		t.Fatalf("sent: %+v", rows)
	}
	revision := revisionTest(t, g, source.LatestCatalogId)
	if revision.NotificationStatus != "sent" || revision.NotificationAttempts != 2 {
		t.Fatalf("legacy display: %+v", revision)
	}
}
func TestNotificationStableRecoveryAndCooldown(t *testing.T) {
	n, at := testNotifier(t)
	g := n.gateway
	source := virtualServiceServer(t, g.Repo.DB, "Demo", "demo", true)
	scope := repo.ScopeKey("server", source.Id)
	observed(t, n, scope, "queue", true, *at)
	if len(notificationRows(t, n)) != 0 {
		t.Fatal("queue notified before threshold")
	}
	*at = at.Add(time.Minute)
	observed(t, n, scope, "queue", true, *at)
	if err := n.deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	*at = at.Add(time.Second)
	observed(t, n, scope, "queue", false, *at)
	*at = at.Add(30 * time.Second)
	observed(t, n, scope, "queue", true, *at)
	*at = at.Add(time.Second)
	observed(t, n, scope, "queue", false, *at)
	*at = at.Add(59 * time.Second)
	observed(t, n, scope, "queue", false, *at)
	if len(notificationRows(t, n)) != 1 {
		t.Fatal("unstable recovery notified")
	}
	*at = at.Add(time.Second)
	observed(t, n, scope, "queue", false, *at)
	rows := notificationRows(t, n)
	if len(rows) != 2 || rows[1].Phase != "recovery" {
		t.Fatalf("stable recovery: %+v", rows)
	}
	// New short episode does not bypass the shared cooldown.
	observed(t, n, scope, "queue", true, *at)
	*at = at.Add(time.Minute)
	observed(t, n, scope, "queue", true, *at)
	if len(notificationRows(t, n)) != 2 {
		t.Fatal("flap bypassed cooldown")
	}
}
func TestNotificationRecoveryRequiresSentAlert(t *testing.T) {
	n, at := testNotifier(t)
	observed(t, n, "server:1", "sync", true, *at)
	*at = at.Add(time.Second)
	observed(t, n, "server:1", "sync", false, *at)
	rows := notificationRows(t, n)
	if len(rows) != 1 || rows[0].Status != "cancelled" {
		t.Fatalf("unsent recovery: %+v", rows)
	}
}
func TestNotificationSyncFinalAttemptAndLateCompletion(t *testing.T) {
	n, at := testNotifier(t)
	g := n.gateway
	server := virtualServiceServer(t, g.Repo.DB, "Demo", "demo", true)
	late := model.ToolSyncRecord{ServerId: server.Id, ServerName: *server.Name, Trigger: "manual", Status: "running", StartedAt: *at}
	if err := g.Repo.DB.Create(&late).Error; err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 3; attempt++ {
		*at = at.Add(time.Second)
		e := model.ToolSyncRecord{ServerId: server.Id, ServerName: *server.Name, Trigger: "scheduled", Attempt: attempt, Status: "failed", StartedAt: *at, FinishedAt: at}
		if err := g.Repo.DB.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
		if err := n.collect(context.Background()); err != nil {
			t.Fatal(err)
		}
		want := 0
		if attempt == 3 {
			want = 1
		}
		if len(notificationRows(t, n)) != want {
			t.Fatalf("premature sync alert at %d", attempt)
		}
	}
	if err := n.deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	*at = at.Add(time.Second)
	if err := g.Repo.DB.Model(&late).Updates(map[string]any{"status": "success", "finished_at": *at}).Error; err != nil {
		t.Fatal(err)
	}
	if err := n.collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows := notificationRows(t, n)
	if len(rows) != 2 || rows[1].Phase != "recovery" {
		t.Fatalf("late completion lost: %+v", rows)
	}
}
func TestNotificationSettingsInheritanceValidationAndConflict(t *testing.T) {
	n, _ := testNotifier(t)
	g := n.gateway
	server := virtualServiceServer(t, g.Repo.DB, "Demo", "demo", true)
	scope := repo.ScopeKey("server", server.Id)
	disabled := false
	seconds := 120
	input := model.NotificationSetting{Scope: scope, Policy: model.NotificationPolicy{Health: &disabled, QueueSeconds: &seconds}}
	view, err := g.SaveNotificationSettings(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if *view.Effective.Health || *view.Effective.QueueSeconds != 120 || *view.Global.QueueSeconds != 60 || !*view.Effective.Sync {
		t.Fatalf("inheritance: %+v", view)
	}
	if _, err := g.SaveNotificationSettings(context.Background(), input); err == nil {
		t.Fatal("stale config accepted")
	}
	global, err := g.NotificationSettings(context.Background(), "global")
	if err != nil {
		t.Fatal(err)
	}
	recipient := []string{"new@example.com"}
	global.Policy.Recipients = &recipient
	if _, err := g.SaveNotificationSettings(context.Background(), global.NotificationSetting); err != nil {
		t.Fatal(err)
	}
	view, err = g.NotificationSettings(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	if (*view.Effective.Recipients)[0] != "new@example.com" || *view.Effective.Health {
		t.Fatal("live field inheritance failed")
	}
	invalid := 0
	view.Policy.QueueSeconds = &invalid
	if _, err := g.SaveNotificationSettings(context.Background(), view.NotificationSetting); err == nil {
		t.Fatal("invalid duration accepted")
	}
	bad := []string{"ops@example.com\r\nBcc: x@example.com"}
	view.Policy.Recipients = &bad
	view.Policy.QueueSeconds = nil
	if _, err := g.SaveNotificationSettings(context.Background(), view.NotificationSetting); err == nil {
		t.Fatal("invalid mail accepted")
	}
}
func TestNotificationRestartAndBoundedRetries(t *testing.T) {
	n, at := testNotifier(t)
	observed(t, n, "server:1", "circuit", true, *at)
	rows := notificationRows(t, n)
	if err := n.gateway.Repo.DB.Model(&rows[0]).Updates(map[string]any{"status": "sending", "attempts": 3}).Error; err != nil {
		t.Fatal(err)
	}
	if err := n.recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows = notificationRows(t, n)
	if rows[0].Status != "failed" {
		t.Fatal("final interrupted attempt stuck")
	}
	var state model.AlertState
	n.gateway.Repo.DB.First(&state, "key=?", "server:1:circuit")
	if state.Status != "interrupted" || len(rows) != 1 {
		t.Fatal("restart treated as recovery")
	}
}
func TestNotificationDisableAndRecipientChangesAffectQueuedMail(t *testing.T) {
	n, at := testNotifier(t)
	g := n.gateway
	server := virtualServiceServer(t, g.Repo.DB, "Demo", "demo", true)
	scope := repo.ScopeKey("server", server.Id)
	observed(t, n, scope, "sync", true, *at)
	view, err := g.NotificationSettings(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	to := []string{"changed@example.com"}
	view.Policy.Recipients = &to
	if _, err := g.SaveNotificationSettings(context.Background(), view.NotificationSetting); err != nil {
		t.Fatal(err)
	}
	n.send = func(_ context.Context, _ infra.ToolChangeEmailCfg, row model.Notification) error {
		if len(row.Recipients) != 1 || row.Recipients[0] != to[0] {
			t.Fatal("stale recipients")
		}
		return nil
	}
	if err := n.deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	*at = at.Add(31 * time.Minute)
	observed(t, n, scope, "health", true, *at)
	view, err = g.NotificationSettings(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	off := false
	view.Policy.Enabled = &off
	if _, err := g.SaveNotificationSettings(context.Background(), view.NotificationSetting); err != nil {
		t.Fatal(err)
	}
	if err := n.deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows := notificationRows(t, n)
	if len(rows) != 2 || rows[1].Status != "disabled" || rows[1].Attempts != 0 {
		t.Fatalf("disabled policy bypassed: %+v", rows)
	}
}

func TestNotificationHealthConfirmationAndGeneration(t *testing.T) {
	n, at := testNotifier(t)
	g := n.gateway
	server := virtualServiceServer(t, g.Repo.DB, "Demo", "demo", true)
	emit := func(status string, generation uint64) {
		t.Helper()
		*at = at.Add(time.Second)
		e := model.ServerHealthEvent{ServerId: server.Id, ServerName: *server.Name, HealthGeneration: generation, ToStatus: status, OccurredAt: *at}
		if err := g.Repo.DB.Create(&e).Error; err != nil {
			t.Fatal(err)
		}
		if err := n.collect(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	emit("degraded", server.HealthGeneration)
	emit("unknown", server.HealthGeneration)
	emit("unhealthy", server.HealthGeneration+1)
	if len(notificationRows(t, n)) != 0 {
		t.Fatal("unconfirmed/stale health triggered")
	}
	emit("unhealthy", server.HealthGeneration)
	if err := n.deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	emit("healthy", server.HealthGeneration)
	rows := notificationRows(t, n)
	if len(rows) != 2 || rows[1].Phase != "recovery" || !strings.Contains(rows[1].Body, "确认恢复") {
		t.Fatalf("health recovery: %+v", rows)
	}
}
func TestNotificationReminderDoesNotAccumulateDuringRetries(t *testing.T) {
	n, at := testNotifier(t)
	g := n.gateway
	server := virtualServiceServer(t, g.Repo.DB, "Demo", "demo", true)
	scope := repo.ScopeKey("server", server.Id)
	observed(t, n, scope, "sync", true, *at)
	*at = at.Add(31 * time.Minute)
	if err := n.collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notificationRows(t, n)) != 1 {
		t.Fatal("queued alert accumulated a reminder")
	}
	if err := n.deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := n.collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notificationRows(t, n)) != 1 {
		t.Fatal("immediate reminder after late SMTP delivery")
	}
	*at = at.Add(30 * time.Minute)
	if err := n.collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows := notificationRows(t, n)
	if len(rows) != 2 || rows[1].Phase != "reminder" {
		t.Fatalf("reminder missing: %+v", rows)
	}
	if err := n.collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notificationRows(t, n)) != 2 {
		t.Fatal("reminder cooldown ignored")
	}
}
func TestNotificationToolHistoryImportAndRestartDisplay(t *testing.T) {
	n, at := testNotifier(t)
	g := n.gateway
	for _, status := range []string{"sent", "failed", "disabled", "sending"} {
		row := model.ToolCatalogRevision{ServerId: 1, ServerName: "Old", DetectedAt: *at, NotificationStatus: status, NotificationAttempts: 3}
		if err := g.Repo.DB.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := g.Repo.DB.Transaction(n.importToolChanges); err != nil {
			t.Fatal(err)
		}
	}
	rows := notificationRows(t, n)
	if len(rows) != 4 || rows[0].Status != "sent" || rows[1].Status != "failed" || rows[2].Status != "disabled" || rows[3].Status != "failed" {
		t.Fatalf("history import: %+v", rows)
	}
	if err := n.deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notificationRows(t, n)) != 4 {
		t.Fatal("historical notifications resent")
	}
}

func TestVirtualNotificationOverrides(t *testing.T) {
	n, _ := testNotifier(t)
	g := n.gateway
	v := model.VirtualMCP{Name: "Entry", Slug: "entry", Enabled: true}
	if err := g.Repo.DB.Create(&v).Error; err != nil {
		t.Fatal(err)
	}
	scope := repo.ScopeKey("virtual", v.Id)
	seconds := 90
	view, err := g.SaveNotificationSettings(context.Background(), model.NotificationSetting{Scope: scope, Policy: model.NotificationPolicy{QueueSeconds: &seconds}})
	if err != nil || *view.Effective.QueueSeconds != 90 || *view.Global.QueueSeconds != 60 {
		t.Fatalf("virtual override: %+v %v", view, err)
	}
	on := true
	view.Policy.Health = &on
	if _, err := g.SaveNotificationSettings(context.Background(), view.NotificationSetting); err == nil {
		t.Fatal("upstream health configured on virtual entry")
	}
}

func TestLateSMTPRecipientsFillOnlyUntouchedEmptyDefault(t *testing.T) {
	n, _ := testNotifier(t)
	g := n.gateway
	// Simulate an initial boot without recipients, followed by a TOML update.
	empty := []string{}
	initial := model.DefaultNotificationPolicy(false, empty)
	if err := g.Repo.DB.Model(&model.NotificationSetting{}).Where("scope='global'").Updates(map[string]any{"policy": policyJSON(initial), "recipients_edited": false}).Error; err != nil {
		t.Fatal(err)
	}
	cfg := infra.ToolChangeEmailCfg{To: []string{"file-default@example.com"}}
	if err := g.initializeNotifications(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	view, err := g.NotificationSettings(context.Background(), "global")
	if err != nil {
		t.Fatal(err)
	}
	if len(*view.Effective.Recipients) != 1 || (*view.Effective.Recipients)[0] != cfg.To[0] {
		t.Fatal("late file default not imported")
	}
	// An intentional clear in the UI must survive the next restart.
	view.Policy.Recipients = &empty
	if _, err := g.SaveNotificationSettings(context.Background(), view.NotificationSetting); err != nil {
		t.Fatal(err)
	}
	if err := g.initializeNotifications(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	view, err = g.NotificationSettings(context.Background(), "global")
	if err != nil {
		t.Fatal(err)
	}
	if len(*view.Effective.Recipients) != 0 {
		t.Fatal("file default overwrote explicit UI clear")
	}
}

func TestNotificationEligibility(t *testing.T) {
	for _, tc := range []struct {
		name, kind, phase, want string
		smtp, enabled, recovery bool
		recipients              []string
	}{
		{"allowed", "health", "alert", "", true, true, true, []string{"ops@example.com"}},
		{"rules precede transport", "health", "alert", "通知规则已关闭", false, false, true, nil},
		{"SMTP disabled", "health", "alert", "SMTP 未启用", false, true, true, []string{"ops@example.com"}},
		{"missing recipients", "toolChange", "change", "未配置收件人", true, true, true, nil},
		{"recovery disabled", "health", "recovery", "通知规则已关闭", true, true, false, []string{"ops@example.com"}},
		{"unknown event", "unknown", "alert", "通知规则已关闭", true, true, true, []string{"ops@example.com"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy := model.DefaultNotificationPolicy(tc.enabled, tc.recipients)
			policy.Recovery = &tc.recovery
			if got := notificationDisabledReason(policy, tc.kind, tc.phase, tc.smtp); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
