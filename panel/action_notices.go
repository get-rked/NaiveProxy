package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
)

// Event identity is independent of the affected account. A cleared action must
// stay cleared on replay, while another action against the same target is new.
type actionEvent struct {
	auditEntry
	ID string `json:"event_id"`
}

var actionLabels = map[string]string{
	"cli.change_panel_domains_flow":  "Настройка доменов",
	"cli.change_panel_basepath_flow": "Настройка адреса панели",
	"cli.change_panel_admin_flow":    "Настройка администратора",
	"cli.cleanup_managed_garbage":    "Очистка временных файлов",
	"audit.clear":                    "Очистка журнала событий",
	"panel.set-port":                 "Изменение порта подключения",
	"cli.change_port_flow":           "Изменение порта подключения",
	"panel.set-domains":              "Изменение доменов",
	"panel.rotate-basepath":          "Смена адреса панели",
	"panel.reset-admin":              "Сброс администратора",
	"panel.reset-totp":               "Сброс второго фактора",
	"cli.cleanup":                    "Очистка временных файлов",
	"users.create":                   "Создание пользователя", "users.delete": "Удаление пользователя",
	"users.rename": "Переименование пользователя", "users.rotate": "Смена пароля",
	"users.update": "Изменение лимитов и доступа", "users.reset-traffic": "Сброс трафика",
	"outbounds.update":          "Изменение серверной маршрутизации",
	"users.subscription.rotate": "Обновление подписки", "routing.update": "Изменение маршрутизации",
	"decoy.update": "Публикация сайта", "connection.update": "Изменение подключения",
	"acl.update": "Изменение ACL", "backups.create": "Создание резервной копии",
	"backups.restore": "Восстановление", "backups.delete": "Удаление резервной копии",
	"update.stable": "Обновление сервера", "audit.policy.set": "Настройка журнала",
	"operation.finish": "Операция сервера",
}

func (s *server) refreshActionNotices(ctx context.Context) {
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var audit struct {
		Events []actionEvent `json:"events"`
	}
	if s.manager.call(c, "audit.list", nil, &audit) != nil {
		return
	}
	if err := s.history.importActions(c, audit.Events, time.Now().Unix()); err != nil {
		log.Printf("action notifications: %v", err)
	}
}

func (h *historyStore) importActions(ctx context.Context, events []actionEvent, now int64) error {
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	type subject struct{ label, target string }
	pending := map[string]subject{}
	for _, e := range events {
		label, ok := actionLabels[e.Action]
		if !ok || e.At < now-86400 || e.At > now+60 {
			continue
		}
		target := e.Target
		if e.Status == "accepted" {
			parts := strings.Split(target, " / ")
			name := ""
			if len(parts) == 2 {
				name = parts[0]
			}
			pending[parts[len(parts)-1]] = subject{label, name}
			continue
		}
		if e.Action == "operation.finish" {
			target = ""
			if item, ok := pending[e.Target]; ok {
				label, target = item.label, item.target
			}
		}
		level, detail := "info", "Выполнено"
		switch e.Status {
		case "failed", "error":
			level, detail = "error", "Ошибка"
		case "completed":
			detail = "Завершено"
		case "ok", "succeeded":
		default:
			continue
		}
		if target != "" {
			detail += " · " + boundedText(target, 64)
		}
		raw, _ := json.Marshal(e)
		key := fmt.Sprintf("operation:%x", sha256.Sum256(raw))
		// Honour legacy per-target dismissals only for events predating that clear.
		// Never update a replayed row: its read state and original time are immutable.
		_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO notices(key,title,detail,level,at)
    SELECT ?,?,?,?,? WHERE NOT EXISTS (SELECT 1 FROM notice_dismissals
    WHERE key=? OR (key=? AND at>=? AND ?='')) AND NOT EXISTS
    (SELECT 1 FROM notices WHERE key=? AND at>=? AND ?='')`,
			key, label, detail, level, e.At, key, "operation:"+e.Target, e.At, e.ID, "operation:"+e.Target, e.At, e.ID)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
