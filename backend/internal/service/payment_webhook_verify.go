package service

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"entgo.io/ent/dialect"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/pkg/servertiming"
)

// ErrPaymentUpstreamVerifyRejected is returned by HandleWebhookNotification when
// the upstream provider explicitly contradicts a (signature-valid) webhook
// notification, e.g. the provider's order query reports the order as unpaid or
// with a different amount / trade number. Webhook handlers must NOT ack such a
// notification as success.
var ErrPaymentUpstreamVerifyRejected = errors.New("payment upstream verification rejected")

// paymentWebhookUpstreamVerifyTimeout bounds the upstream order query performed
// before crediting a webhook notification.
const paymentWebhookUpstreamVerifyTimeout = 10 * time.Second

// Audit actions written by the webhook upstream verification.
const (
	paymentAuditUpstreamVerifyRejected    = "PAYMENT_UPSTREAM_VERIFY_REJECTED"
	paymentAuditUpstreamVerifyUnavailable = "PAYMENT_UPSTREAM_VERIFY_UNAVAILABLE"
	paymentAuditUpstreamVerified          = "PAYMENT_UPSTREAM_VERIFIED"
	paymentAuditTradeNoReused             = "PAYMENT_TRADE_NO_REUSED"
)

// Rejection reasons produced by evaluateEasyPayUpstreamVerification.
const (
	upstreamVerifyReasonNotPaid         = "upstream_not_paid"
	upstreamVerifyReasonAmountMismatch  = "upstream_amount_mismatch"
	upstreamVerifyReasonTradeNoMismatch = "upstream_trade_no_mismatch"
)

// HandleWebhookNotification is the webhook-only entry point for payment
// notifications. For EasyPay success notifications it first re-checks the
// order against the upstream provider's order query (defense in depth against
// forged callbacks) and only then delegates to HandlePaymentNotification.
//
// Do not use this from checkPaid / reconcile paths: those already derive their
// notification from an upstream query and call HandlePaymentNotification
// directly.
func (s *PaymentService) HandleWebhookNotification(ctx context.Context, n *payment.PaymentNotification, pk string) error {
	if n == nil {
		return nil
	}
	if n.Status != payment.NotificationStatusSuccess {
		return s.HandlePaymentNotification(ctx, n, pk)
	}
	if payment.GetBasePaymentType(strings.TrimSpace(pk)) == payment.TypeEasyPay {
		if err := s.verifyEasyPayWebhookUpstream(ctx, n, pk); err != nil {
			return err
		}
	}
	return s.HandlePaymentNotification(ctx, n, pk)
}

// verifyEasyPayWebhookUpstream re-queries the order's own provider instance
// before an EasyPay webhook is allowed to credit the order.
//
//   - upstream explicitly contradicts the notification -> ErrPaymentUpstreamVerifyRejected
//   - upstream query unavailable (provider/network error) -> reject by default + audit
//   - order unknown -> ErrOrderNotFound (handler acks, same as before)
func (s *PaymentService) verifyEasyPayWebhookUpstream(ctx context.Context, n *payment.PaymentNotification, pk string) error {
	order, err := s.lookupWebhookNotificationOrder(ctx, n.OrderID)
	if err != nil {
		return err
	}

	switch order.Status {
	case OrderStatusPending, OrderStatusCancelled, OrderStatusExpired:
	default:
		// Already paid / completed / refunded orders: duplicate notifications are
		// handled idempotently by HandlePaymentNotification without crediting.
		return nil
	}

	notifyTradeNo := strings.TrimSpace(n.TradeNo)
	if notifyTradeNo != "" {
		otherIDs, qErr := s.entClient.PaymentOrder.Query().
			Where(
				paymentorder.PaymentTradeNo(notifyTradeNo),
				paymentorder.IDNEQ(order.ID),
			).
			Limit(1).
			IDs(ctx)
		if qErr != nil {
			return fmt.Errorf("check trade_no reuse for order %d: %w", order.ID, qErr)
		}
		if len(otherIDs) > 0 {
			s.writeAuditLogOnce(ctx, order.ID, paymentAuditTradeNoReused, pk, map[string]any{
				"tradeNo":      notifyTradeNo,
				"otherOrderID": otherIDs[0],
				"notifyAmount": n.Amount,
			})
			slog.Error("[Payment Webhook] trade_no already used by another order, rejecting notification",
				"orderID", order.ID,
				"outTradeNo", order.OutTradeNo,
				"tradeNo", notifyTradeNo,
				"otherOrderID", otherIDs[0],
				"provider", pk,
			)
			return fmt.Errorf("%w: order %d trade_no %s already used by order %d",
				ErrPaymentUpstreamVerifyRejected, order.ID, notifyTradeNo, otherIDs[0])
		}
	}

	prov, err := s.getOrderProvider(ctx, order)
	if err != nil || prov == nil {
		if err == nil {
			err = errors.New("order provider is unavailable")
		}
		return s.recordUpstreamVerifyUnavailable(ctx, order, pk, notifyTradeNo, "", err)
	}
	queryRef := paymentOrderQueryReference(order, prov)
	if queryRef == "" {
		return s.recordUpstreamVerifyUnavailable(ctx, order, pk, notifyTradeNo, queryRef, errors.New("empty upstream query reference"))
	}

	queryCtx, cancel := context.WithTimeout(ctx, paymentWebhookUpstreamVerifyTimeout)
	defer cancel()
	finishProviderCall := servertiming.ObserveDependency(ctx, "payment")
	resp, err := prov.QueryOrder(queryCtx, queryRef)
	finishProviderCall()
	if err != nil || resp == nil {
		if err == nil {
			err = errors.New("upstream query returned no response")
		}
		return s.recordUpstreamVerifyUnavailable(ctx, order, pk, notifyTradeNo, queryRef, err)
	}

	ok, reason := evaluateEasyPayUpstreamVerification(order, n, resp, queryRef)
	if !ok {
		s.writeAuditLogOnce(ctx, order.ID, paymentAuditUpstreamVerifyRejected, pk, map[string]any{
			"reason":          reason,
			"notifyTradeNo":   n.TradeNo,
			"notifyAmount":    n.Amount,
			"upstreamStatus":  resp.Status,
			"upstreamAmount":  resp.Amount,
			"upstreamTradeNo": resp.TradeNo,
			"queryRef":        queryRef,
		})
		slog.Error("[Payment Webhook] upstream verification rejected notification",
			"orderID", order.ID,
			"outTradeNo", order.OutTradeNo,
			"reason", reason,
			"notifyTradeNo", n.TradeNo,
			"notifyAmount", n.Amount,
			"upstreamStatus", resp.Status,
			"upstreamAmount", resp.Amount,
			"upstreamTradeNo", resp.TradeNo,
			"queryRef", queryRef,
			"provider", pk,
		)
		return fmt.Errorf("%w: order %d: %s", ErrPaymentUpstreamVerifyRejected, order.ID, reason)
	}

	s.writeAuditLogOnce(ctx, order.ID, paymentAuditUpstreamVerified, pk, map[string]any{
		"notifyTradeNo":   n.TradeNo,
		"notifyAmount":    n.Amount,
		"upstreamStatus":  resp.Status,
		"upstreamAmount":  resp.Amount,
		"upstreamTradeNo": resp.TradeNo,
		"queryRef":        queryRef,
	})
	return nil
}

// claimEasyPayTradeNo reserves a transaction ID before any fulfillment entry
// point can credit an order. PostgreSQL advisory locks serialize competing
// claims across processes; the reservation commits before fulfillment so a
// failed/retried fulfillment cannot make the transaction reusable.
func (s *PaymentService) claimEasyPayTradeNo(ctx context.Context, orderID int64, tradeNo string) error {
	if tradeNo == "" {
		return fmt.Errorf("%w: missing EasyPay trade_no", ErrPaymentUpstreamVerifyRejected)
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return fmt.Errorf("begin trade_no claim: %w", err)
	}
	defer tx.Rollback()
	client := tx.Client()
	if currentDialect := client.Driver().Dialect(); currentDialect != dialect.Postgres && currentDialect != dialect.SQLite {
		return fmt.Errorf("unsupported payment trade_no claim dialect: %s", currentDialect)
	}
	if client.Driver().Dialect() == dialect.Postgres {
		// Hash collisions only serialize unrelated claims; equality is checked
		// against the complete transaction ID below.
		digest := sha256.Sum256([]byte("payment:easypay:trade_no:" + tradeNo))
		rows, lockErr := client.QueryContext(ctx, "SELECT pg_advisory_xact_lock($1)", int64(binary.BigEndian.Uint64(digest[:8])))
		if lockErr != nil {
			return fmt.Errorf("lock trade_no claim: %w", lockErr)
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	// Lock the target row before reading: also obtains SQLite's write lock
	// for local tests and serializes different trade IDs claiming one order.
	if _, err := client.ExecContext(ctx, "UPDATE payment_orders SET fee_rate = fee_rate WHERE id = $1", orderID); err != nil {
		return fmt.Errorf("lock payment order: %w", err)
	}
	order, err := client.PaymentOrder.Get(ctx, orderID)
	if err != nil {
		return err
	}
	if existing := strings.TrimSpace(order.PaymentTradeNo); existing != "" && existing != tradeNo {
		return fmt.Errorf("%w: order %d already bound to another trade_no", ErrPaymentUpstreamVerifyRejected, orderID)
	}
	otherIDs, err := client.PaymentOrder.Query().Where(paymentorder.PaymentTradeNo(tradeNo), paymentorder.IDNEQ(orderID)).Limit(1).IDs(ctx)
	if err != nil {
		return fmt.Errorf("check trade_no claim: %w", err)
	}
	if len(otherIDs) > 0 {
		return fmt.Errorf("%w: order %d trade_no already used by order %d", ErrPaymentUpstreamVerifyRejected, orderID, otherIDs[0])
	}
	if _, err := client.ExecContext(ctx, "UPDATE payment_orders SET payment_trade_no = $1 WHERE id = $2", tradeNo, orderID); err != nil {
		return fmt.Errorf("reserve trade_no: %w", err)
	}
	return tx.Commit()
}

// lookupWebhookNotificationOrder mirrors the order lookup performed by
// HandlePaymentNotification (out_trade_no first, legacy "sub2_N" fallback).
func (s *PaymentService) lookupWebhookNotificationOrder(ctx context.Context, outTradeNo string) (*dbent.PaymentOrder, error) {
	order, err := s.entClient.PaymentOrder.Query().Where(paymentorder.OutTradeNo(outTradeNo)).Only(ctx)
	if err == nil {
		return order, nil
	}
	if oid, ok := parseLegacyPaymentOrderID(outTradeNo, err); ok {
		legacy, getErr := s.entClient.PaymentOrder.Get(ctx, oid)
		if getErr == nil {
			return legacy, nil
		}
		if dbent.IsNotFound(getErr) {
			return nil, fmt.Errorf("%w: out_trade_no=%s", ErrOrderNotFound, outTradeNo)
		}
		return nil, fmt.Errorf("lookup legacy order %d failed for out_trade_no %s: %w", oid, outTradeNo, getErr)
	}
	if dbent.IsNotFound(err) {
		return nil, fmt.Errorf("%w: out_trade_no=%s", ErrOrderNotFound, outTradeNo)
	}
	return nil, fmt.Errorf("lookup order failed for out_trade_no %s: %w", outTradeNo, err)
}

// recordUpstreamVerifyUnavailable handles an upstream verification attempt that
// could not complete (provider unresolved / query error). It rejects by default;
// an instance must explicitly set "strictUpstreamVerify" to a false value to
// retain the legacy fail-open behavior.
func (s *PaymentService) recordUpstreamVerifyUnavailable(ctx context.Context, order *dbent.PaymentOrder, pk, tradeNo, queryRef string, cause error) error {
	errMsg := psErrMsg(cause)
	strict := true
	if inst, instErr := s.getOrderProviderInstance(ctx, order); instErr == nil && inst != nil && s.loadBalancer != nil {
		if cfg, cfgErr := s.loadBalancer.GetInstanceConfig(ctx, int64(inst.ID)); cfgErr == nil {
			strict = easyPayStrictUpstreamVerify(cfg)
		}
	}
	s.writeAuditLogOnce(ctx, order.ID, paymentAuditUpstreamVerifyUnavailable, pk, map[string]any{
		"error":    errMsg,
		"tradeNo":  tradeNo,
		"queryRef": queryRef,
		"strict":   strict,
	})
	if strict {
		slog.Error("[Payment Webhook] upstream verification unavailable, rejecting (strict mode)",
			"orderID", order.ID,
			"outTradeNo", order.OutTradeNo,
			"tradeNo", tradeNo,
			"queryRef", queryRef,
			"provider", pk,
			"error", errMsg,
		)
		return fmt.Errorf("%w: upstream verification unavailable (%s)", ErrPaymentUpstreamVerifyRejected, errMsg)
	}
	slog.Warn("[Payment Webhook] upstream verification unavailable, proceeding (fail-open)",
		"orderID", order.ID,
		"outTradeNo", order.OutTradeNo,
		"tradeNo", tradeNo,
		"queryRef", queryRef,
		"provider", pk,
		"error", errMsg,
	)
	return nil
}

// easyPayStrictUpstreamVerify defaults to strict verification. Only an explicit
// false value preserves the legacy fail-open behavior.
func easyPayStrictUpstreamVerify(cfg map[string]string) bool {
	if cfg == nil {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(cfg["strictUpstreamVerify"])) {
	case "false", "0", "no", "off":
		return false
	default:
		return true
	}
}

// writeAuditLogOnce avoids repeated inserts for the same (order, action), which
// would collide with the production unique index on payment_audit_logs when a
// provider retries the same webhook.
func (s *PaymentService) writeAuditLogOnce(ctx context.Context, oid int64, action, op string, detail map[string]any) {
	if s.hasAuditLog(ctx, oid, action) {
		return
	}
	s.writeAuditLog(ctx, oid, action, op, detail)
}

// evaluateEasyPayUpstreamVerification decides whether an upstream order query
// result corroborates a webhook notification. It is a pure function so the
// decision rules can be tested in isolation.
func evaluateEasyPayUpstreamVerification(order *dbent.PaymentOrder, n *payment.PaymentNotification, resp *payment.QueryOrderResponse, queryRef string) (bool, string) {
	if resp == nil || resp.Status != payment.ProviderStatusPaid {
		return false, upstreamVerifyReasonNotPaid
	}
	notifyAmount := 0.0
	notifyTradeNo := ""
	if n != nil {
		notifyAmount = n.Amount
		notifyTradeNo = strings.TrimSpace(n.TradeNo)
	}
	if !isValidProviderAmount(resp.Amount) || !isValidProviderAmount(notifyAmount) || math.Abs(resp.Amount-notifyAmount) > paymentAmountToleranceForCurrency(PaymentOrderCurrency(order)) {
		return false, upstreamVerifyReasonAmountMismatch
	}
	upstreamTradeNo := strings.TrimSpace(resp.TradeNo)
	if upstreamTradeNo != "" && upstreamTradeNo != strings.TrimSpace(queryRef) && notifyTradeNo != "" && upstreamTradeNo != notifyTradeNo {
		return false, upstreamVerifyReasonTradeNoMismatch
	}
	return true, ""
}
