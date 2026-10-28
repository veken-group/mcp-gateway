package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/veken/veken-mcp-gateway/internal/model"
	"github.com/veken/veken-mcp-gateway/internal/repo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (g *Gateway) notificationScope(ctx context.Context, scope string) error {
	if scope == "global" {
		return nil
	}
	parts := strings.Split(scope, ":")
	if len(parts) != 2 {
		return ValidationError{"通知配置范围无效"}
	}
	id, err := strconv.ParseUint(parts[1], 10, 32)
	if err != nil || id == 0 || fmt.Sprint(id) != parts[1] {
		return ValidationError{"通知配置范围无效"}
	}
	db := g.Repo.DB.WithContext(ctx)
	switch parts[0] {
	case "server":
		err = db.First(&model.Server{}, id).Error
	case "virtual":
		err = db.First(&model.VirtualMCP{}, id).Error
	default:
		return ValidationError{"通知配置范围无效"}
	}
	return monitorError(err)
}
func validateNotificationPolicy(p model.NotificationPolicy) error {
	if len(*p.Recipients) > 100 {
		return ValidationError{"收件人最多 100 个"}
	}
	for _, raw := range *p.Recipients {
		if strings.ContainsAny(raw, "\r\n") {
			return ValidationError{"邮件地址无效"}
		}
		if _, err := mail.ParseAddress(raw); err != nil {
			return ValidationError{"邮件地址无效"}
		}
	}
	if *p.Enabled && len(*p.Recipients) == 0 {
		return ValidationError{"开启通知前请至少设置一个收件人"}
	}
	if *p.QueueSeconds < 5 || *p.QueueSeconds > 86400 {
		return ValidationError{"排队阈值应为 5–86400 秒"}
	}
	if *p.RepeatSeconds < 60 || *p.RepeatSeconds > 604800 {
		return ValidationError{"重复提醒间隔应为 60–604800 秒"}
	}
	if *p.RecoverySeconds < 1 || *p.RecoverySeconds > 3600 {
		return ValidationError{"稳定恢复时间应为 1–3600 秒"}
	}
	return nil
}
func (g *Gateway) NotificationSettings(ctx context.Context, scope string) (*model.NotificationSettingsView, error) {
	if err := g.notificationScope(ctx, scope); err != nil {
		return nil, err
	}
	out := &model.NotificationSettingsView{NotificationSetting: model.NotificationSetting{Scope: scope}, SMTPEnabled: g.NotificationSMTPEnabled}
	err := g.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.First(&out.NotificationSetting, "scope=?", scope).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		out.Global, err = repo.NotificationPolicy(tx, "global")
		if err != nil {
			return err
		}
		out.Effective, err = repo.NotificationPolicy(tx, scope)
		return err
	})
	return out, err
}
func (g *Gateway) SaveNotificationSettings(ctx context.Context, input model.NotificationSetting) (*model.NotificationSettingsView, error) {
	if err := g.notificationScope(ctx, input.Scope); err != nil {
		return nil, err
	}
	err := g.Repo.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		base, err := repo.NotificationPolicy(tx, "global")
		if err != nil {
			return err
		}
		if input.Scope == "global" {
			base = model.DefaultNotificationPolicy(false, nil)
		}
		effective := input.Policy.Resolve(base)
		if err := validateNotificationPolicy(effective); err != nil {
			return err
		}
		// A global edit must not leave an enabled override without any recipients.
		if input.Scope == "global" {
			var locals []model.NotificationSetting
			if err := tx.Where("scope <> 'global'").Find(&locals).Error; err != nil {
				return err
			}
			for _, local := range locals {
				if err := validateNotificationPolicy(local.Policy.Resolve(effective)); err != nil {
					return ValidationError{"全局修改与单独配置冲突：" + local.Scope + "，" + err.Error()}
				}
			}
		}
		if strings.HasPrefix(input.Scope, "virtual:") && (input.Policy.Health != nil || input.Policy.Sync != nil || input.Policy.Circuit != nil || input.Policy.ToolChange != nil) {
			return ValidationError{"虚拟 MCP 可配置自身排队通知；上游事件请在 Server 配置"}
		}
		if input.Scope == "global" {
			var stored model.NotificationSetting
			if err := tx.First(&stored, "scope=?", "global").Error; err != nil {
				return err
			}
			input.RecipientsEdited = stored.RecipientsEdited || !slices.Equal(recipientValues(stored.Policy.Recipients), recipientValues(input.Policy.Recipients))
		}
		if input.Version == 0 {
			input.Version = 1
			input.UpdatedAt = time.Now().UTC()
			result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&input)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ConflictError{"配置已更新，请刷新后重试"}
			}
			return nil
		}
		result := tx.Model(&model.NotificationSetting{}).Where("scope=? AND version=?", input.Scope, input.Version).Updates(map[string]any{"policy": policyJSON(input.Policy), "version": input.Version + 1, "updated_at": time.Now().UTC(), "recipients_edited": input.RecipientsEdited})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ConflictError{"配置已更新，请刷新后重试"}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return g.NotificationSettings(ctx, input.Scope)
}

func policyJSON(p model.NotificationPolicy) string { raw, _ := json.Marshal(p); return string(raw) }

func recipientValues(values *[]string) []string {
	if values == nil {
		return nil
	}
	return *values
}
