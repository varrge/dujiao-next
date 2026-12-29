package consumer

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/dujiao-next/internal/logger"
	notificationformat "github.com/dujiao-next/internal/modules/notification/application/format"
	notificationcontract "github.com/dujiao-next/internal/modules/notification/contract"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	settingsmessaging "github.com/dujiao-next/internal/modules/settings/schema/messaging"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/telegramidentity"

	"github.com/hibiken/asynq"
)

// handleNotificationDispatch 处理通知中心异步分发任务。
func (c *Consumer) handleNotificationDispatch(ctx context.Context, task *asynq.Task) error {
	if c == nil || task == nil {
		logger.Debugw("worker_notification_dispatch_skip_nil", "consumer_nil", c == nil, "task_nil", task == nil)
		return nil
	}
	if c.NotificationService == nil {
		logger.Warnw("worker_notification_dispatch_skip_service_nil")
		return nil
	}
	var payload queue.NotificationDispatchPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		logger.Warnw("worker_notification_dispatch_unmarshal_failed", "error", err)
		return err
	}
	if strings.TrimSpace(payload.EventType) == "" {
		logger.Debugw("worker_notification_dispatch_skip_empty_event")
		return nil
	}
	if err := c.NotificationService.Dispatch(ctx, payload); err != nil {
		logger.Warnw("worker_notification_dispatch_failed",
			"event_type", payload.EventType,
			"biz_type", payload.BizType,
			"biz_id", payload.BizID,
			"error", err,
		)
		return err
	}
	return nil
}

// handleAffiliateOrderPaid 重试支付后失败的佣金创建；返回错误交由队列按退避重试。
func (c *Consumer) handleAffiliateOrderPaid(_ context.Context, task *asynq.Task) error {
	if c == nil || task == nil || c.AffiliateService == nil {
		return nil
	}
	var payload queue.AffiliateOrderPaidPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil || payload.OrderID == 0 {
		return nil
	}
	return c.AffiliateService.HandleOrderPaid(payload.OrderID)
}

func (c *Consumer) handleReferralSettle(_ context.Context, _ *asynq.Task) error {
	if c == nil || c.Container == nil || c.ReferralStore == nil {
		return nil
	}
	return c.ReferralStore.SettleDue(0, time.Now())
}

// handleAffiliateConfirmCommissions 处理分销佣金确认任务。
func (c *Consumer) handleAffiliateConfirmCommissions(_ context.Context, _ *asynq.Task) error {
	if c == nil || c.AffiliateService == nil {
		logger.Debugw("worker_affiliate_confirm_skip_nil", "consumer_nil", c == nil)
		return nil
	}
	if err := c.AffiliateService.ConfirmDueCommissions(time.Now()); err != nil {
		logger.Warnw("worker_affiliate_confirm_due_failed", "error", err)
		return err
	}
	return nil
}

func (c *Consumer) handleResellerConfirmLedger(_ context.Context, _ *asynq.Task) error {
	if c == nil || c.ResellerAccountingLedger == nil {
		logger.Debugw("worker_reseller_confirm_ledger_skip_nil", "consumer_nil", c == nil)
		return nil
	}
	affected, err := c.ResellerAccountingLedger.ConfirmDueLedgerEntries(time.Now())
	if err != nil {
		logger.Warnw("worker_reseller_confirm_ledger_failed", "error", err)
		return err
	}
	logger.Debugw("worker_reseller_confirm_ledger_ok", "affected", affected)
	return nil
}

func (c *Consumer) handleResellerOrderEmails(ctx context.Context, _ *asynq.Task) error {
	if c == nil || c.Container == nil || c.ResellerStore == nil || c.SettingService == nil || c.EmailSender == nil || c.Config == nil {
		return nil
	}
	return deliverResellerEmails(ctx, c.ResellerStore, c.EmailSender, func() (bool, error) {
		cfg, err := c.SettingService.GetSMTPSetting(c.Config.Email)
		return c.Config.Reseller.Enabled && cfg.Enabled && cfg.OrderNotificationEnabled, err
	}, c.SettingService.GetOrderEmailTemplateSetting)
}

func deliverResellerEmails(ctx context.Context, store resellercontract.OrderEmailStore, sender notificationcontract.EmailSender,
	enabled func() (bool, error), templates func() (settingsmessaging.OrderEmailTemplateSetting, error)) error {
	for range 20 {
		if err := ctx.Err(); err != nil {
			return err
		}
		id, attempt, err := store.ClaimOrderEmail(time.Now())
		if err != nil || id == 0 {
			return err
		}
		ok, err := enabled()
		if err != nil {
			return err
		}
		var msg *resellercontract.OrderEmail
		if ok {
			msg, err = store.GetOrderEmail(id)
			if err != nil {
				return err
			}
		}
		var sentAt *time.Time
		if msg != nil && strings.TrimSpace(msg.Email) != "" && !telegramidentity.IsPlaceholderEmail(msg.Email) {
			setting, err := templates()
			if err != nil {
				return err
			}
			subject, body := resellerEmailText(msg, setting.Templates)
			if err := sender.SendCustomEmail(msg.Email, subject, body); err != nil {
				logger.Warnw("reseller_order_email_failed", "ledger_id", id, "attempt", attempt)
				continue
			}
			now := time.Now()
			sentAt = &now
		}
		if err := store.FinishOrderEmail(id, attempt, sentAt); err != nil {
			return err
		}
	}
	return nil
}

func resellerEmailText(msg *resellercontract.OrderEmail, templates settingsmessaging.OrderEmailTemplatesSetting) (string, string) {
	refund := msg.RefundAmount != ""
	localized := func(t settingsmessaging.OrderEmailTemplatesSetting) settingsmessaging.OrderEmailLocalizedTemplate {
		scene := t.ResellerPaid
		if refund {
			scene = t.ResellerRefund
		}
		return settingsmessaging.ResolveOrderEmailLocaleTemplate(scene, msg.Locale)
	}
	template := localized(templates)
	if !settingsmessaging.ValidResellerEmailTemplate(template, refund) {
		template = localized(settingsmessaging.DefaultOrderEmailTemplateSetting().Templates)
	}
	vars := map[string]any{"domain": msg.Domain, "order_no": msg.OrderNo, "currency": msg.Currency}
	if refund {
		vars["refund_amount"] = msg.RefundAmount
		vars["deduction"] = msg.Deduction.String()
	} else {
		vars["amount"] = msg.ResellerAmount.String()
		vars["base_amount"] = msg.BaseAmount.String()
		vars["profit_amount"] = msg.ProfitAmount.String()
		if msg.AvailableAt != nil {
			vars["available_at"] = msg.AvailableAt.Local().Format("2006-01-02 15:04:05 -07:00")
		}
	}
	subject := notificationformat.RenderTemplate(template.Subject, vars)
	subject = strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)
	return subject, notificationformat.RenderTemplate(template.Body, vars)
}

// handleReconciliationRun 处理对账任务执行。
func (c *Consumer) handleReconciliationRun(ctx context.Context, task *asynq.Task) error {
	if c == nil || task == nil || c.ReconciliationService == nil {
		logger.Debugw("worker_reconciliation_run_skip_nil")
		return nil
	}
	var payload queue.ReconciliationRunPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		logger.Warnw("worker_reconciliation_run_unmarshal_failed", "error", err)
		return err
	}
	if payload.JobID == 0 {
		return nil
	}
	if err := c.ReconciliationService.Execute(ctx, payload.JobID); err != nil {
		logger.Warnw("worker_reconciliation_run_failed",
			"job_id", payload.JobID,
			"error", err,
		)
		return err
	}
	return nil
}
