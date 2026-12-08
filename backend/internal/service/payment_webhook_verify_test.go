//go:build unit

package service

import (
	"context"
	"errors"
	"math"
	"strconv"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

// ---------------------------------------------------------------------------
// evaluateEasyPayUpstreamVerification — pure decision rules
// ---------------------------------------------------------------------------

func TestEvaluateEasyPayUpstreamVerification(t *testing.T) {
	t.Parallel()

	const queryRef = "sub2_webhook_verify_ref"
	order := &dbent.PaymentOrder{OutTradeNo: queryRef, PayAmount: 88}

	tests := []struct {
		name       string
		notify     *payment.PaymentNotification
		resp       *payment.QueryOrderResponse
		wantOK     bool
		wantReason string
	}{
		{
			name:   "paid with matching amount and trade no passes",
			notify: &payment.PaymentNotification{TradeNo: "EP-1", Amount: 88},
			resp:   &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, Amount: 88, TradeNo: "EP-1"},
			wantOK: true,
		},
		{
			name:   "paid within currency tolerance passes",
			notify: &payment.PaymentNotification{TradeNo: "EP-1", Amount: 88},
			resp:   &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, Amount: 88.001, TradeNo: "EP-1"},
			wantOK: true,
		},
		{
			name:       "upstream pending is rejected",
			notify:     &payment.PaymentNotification{TradeNo: "EP-1", Amount: 88},
			resp:       &payment.QueryOrderResponse{Status: payment.ProviderStatusPending, TradeNo: queryRef},
			wantReason: upstreamVerifyReasonNotPaid,
		},
		{
			name:       "upstream failed is rejected",
			notify:     &payment.PaymentNotification{TradeNo: "EP-1", Amount: 88},
			resp:       &payment.QueryOrderResponse{Status: payment.ProviderStatusFailed, Amount: 88, TradeNo: "EP-1"},
			wantReason: upstreamVerifyReasonNotPaid,
		},
		{
			name:       "nil upstream response is rejected as not paid",
			notify:     &payment.PaymentNotification{TradeNo: "EP-1", Amount: 88},
			resp:       nil,
			wantReason: upstreamVerifyReasonNotPaid,
		},
		{
			name:       "upstream amount mismatch is rejected",
			notify:     &payment.PaymentNotification{TradeNo: "EP-1", Amount: 88},
			resp:       &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, Amount: 1, TradeNo: "EP-1"},
			wantReason: upstreamVerifyReasonAmountMismatch,
		},
		{
			name:       "upstream zero amount is rejected",
			notify:     &payment.PaymentNotification{TradeNo: "EP-1", Amount: 88},
			resp:       &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, Amount: 0, TradeNo: "EP-1"},
			wantReason: upstreamVerifyReasonAmountMismatch,
		},
		{
			name:       "upstream NaN amount is rejected",
			notify:     &payment.PaymentNotification{TradeNo: "EP-1", Amount: 88},
			resp:       &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, Amount: math.NaN(), TradeNo: "EP-1"},
			wantReason: upstreamVerifyReasonAmountMismatch,
		},
		{
			name:       "upstream trade no mismatch is rejected",
			notify:     &payment.PaymentNotification{TradeNo: "EP-FORGED", Amount: 88},
			resp:       &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, Amount: 88, TradeNo: "EP-REAL"},
			wantReason: upstreamVerifyReasonTradeNoMismatch,
		},
		{
			name:   "upstream trade no equal to queryRef (not returned upstream) passes",
			notify: &payment.PaymentNotification{TradeNo: "EP-1", Amount: 88},
			resp:   &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, Amount: 88, TradeNo: queryRef},
			wantOK: true,
		},
		{
			name:   "upstream empty trade no passes",
			notify: &payment.PaymentNotification{TradeNo: "EP-1", Amount: 88},
			resp:   &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, Amount: 88},
			wantOK: true,
		},
		{
			name:   "empty notification trade no does not reject on trade no",
			notify: &payment.PaymentNotification{TradeNo: "", Amount: 88},
			resp:   &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, Amount: 88, TradeNo: "EP-REAL"},
			wantOK: true,
		},
		{
			name:   "trade no comparison trims whitespace",
			notify: &payment.PaymentNotification{TradeNo: " EP-1 ", Amount: 88},
			resp:   &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, Amount: 88, TradeNo: "EP-1 "},
			wantOK: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ok, reason := evaluateEasyPayUpstreamVerification(order, tt.notify, tt.resp, queryRef)
			require.Equal(t, tt.wantOK, ok)
			require.Equal(t, tt.wantReason, reason)
		})
	}
}

func TestErrPaymentUpstreamVerifyRejectedIsDistinct(t *testing.T) {
	t.Parallel()
	require.False(t, errors.Is(ErrPaymentUpstreamVerifyRejected, ErrOrderNotFound))
	require.False(t, errors.Is(ErrOrderNotFound, ErrPaymentUpstreamVerifyRejected))
}

// ---------------------------------------------------------------------------
// HandleWebhookNotification — integration with sqlite-backed ent client
// ---------------------------------------------------------------------------

type webhookVerifyQueryProvider struct {
	key          string
	resp         *payment.QueryOrderResponse
	err          error
	queryCalls   int
	lastQueryRef string
}

func (p *webhookVerifyQueryProvider) Name() string        { return "webhook-verify-query-provider" }
func (p *webhookVerifyQueryProvider) ProviderKey() string { return p.key }
func (p *webhookVerifyQueryProvider) SupportedTypes() []payment.PaymentType {
	return []payment.PaymentType{p.key}
}
func (p *webhookVerifyQueryProvider) CreatePayment(context.Context, payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	panic("unexpected call")
}
func (p *webhookVerifyQueryProvider) QueryOrder(_ context.Context, tradeNo string) (*payment.QueryOrderResponse, error) {
	p.queryCalls++
	p.lastQueryRef = tradeNo
	if p.err != nil {
		return nil, p.err
	}
	return p.resp, nil
}
func (p *webhookVerifyQueryProvider) VerifyNotification(context.Context, string, map[string]string) (*payment.PaymentNotification, error) {
	panic("unexpected call")
}
func (p *webhookVerifyQueryProvider) Refund(context.Context, payment.RefundRequest) (*payment.RefundResponse, error) {
	panic("unexpected call")
}

type webhookVerifyFixture struct {
	ctx        context.Context
	client     *dbent.Client
	svc        *PaymentService
	provider   *webhookVerifyQueryProvider
	order      *dbent.PaymentOrder
	userRepo   *mockUserRepo
	redeemRepo *paymentOrderLifecycleRedeemRepo
}

func newWebhookVerifyFixture(t *testing.T, providerKey string, status string, prov *webhookVerifyQueryProvider) *webhookVerifyFixture {
	t.Helper()
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)

	user, err := client.User.Create().
		SetEmail("webhook-verify@example.com").
		SetPasswordHash("hash").
		SetUsername("webhook-verify-user").
		Save(ctx)
	require.NoError(t, err)

	order, err := client.PaymentOrder.Create().
		SetUserID(user.ID).
		SetUserEmail(user.Email).
		SetUserName(user.Username).
		SetAmount(88).
		SetPayAmount(88).
		SetFeeRate(0).
		SetRechargeCode("WEBHOOK-VERIFY-CODE").
		SetOutTradeNo("sub2_webhook_verify_order").
		SetPaymentType(providerKey).
		SetPaymentTradeNo("").
		SetOrderType(payment.OrderTypeBalance).
		SetStatus(status).
		SetExpiresAt(time.Now().Add(time.Hour)).
		SetClientIP("127.0.0.1").
		SetSrcHost("api.example.com").
		Save(ctx)
	require.NoError(t, err)

	userRepo := &mockUserRepo{
		getByIDUser: &User{ID: user.ID, Email: user.Email, Username: user.Username, Balance: 0},
	}
	userRepo.updateBalanceFn = func(_ context.Context, id int64, amount float64) error {
		require.Equal(t, user.ID, id)
		userRepo.getByIDUser.Balance += amount
		return nil
	}
	redeemRepo := &paymentOrderLifecycleRedeemRepo{
		codesByCode: map[string]*RedeemCode{
			order.RechargeCode: {
				ID:     1,
				Code:   order.RechargeCode,
				Type:   RedeemTypeBalance,
				Value:  order.Amount,
				Status: StatusUnused,
			},
		},
	}
	redeemService := NewRedeemService(redeemRepo, userRepo, nil, nil, nil, client, nil, nil)

	if prov == nil {
		prov = &webhookVerifyQueryProvider{}
	}
	prov.key = providerKey
	registry := payment.NewRegistry()
	registry.Register(prov)

	svc := &PaymentService{
		entClient:       client,
		registry:        registry,
		redeemService:   redeemService,
		userRepo:        userRepo,
		providersLoaded: true,
	}
	return &webhookVerifyFixture{
		ctx:        ctx,
		client:     client,
		svc:        svc,
		provider:   prov,
		order:      order,
		userRepo:   userRepo,
		redeemRepo: redeemRepo,
	}
}

func (f *webhookVerifyFixture) notification(tradeNo string) *payment.PaymentNotification {
	return &payment.PaymentNotification{
		TradeNo: tradeNo,
		OrderID: f.order.OutTradeNo,
		Amount:  f.order.PayAmount,
		Status:  payment.NotificationStatusSuccess,
	}
}

func (f *webhookVerifyFixture) reloadOrder(t *testing.T) *dbent.PaymentOrder {
	t.Helper()
	o, err := f.client.PaymentOrder.Get(f.ctx, f.order.ID)
	require.NoError(t, err)
	return o
}

func (f *webhookVerifyFixture) auditLogs(t *testing.T, action string) []*dbent.PaymentAuditLog {
	t.Helper()
	logs, err := f.client.PaymentAuditLog.Query().
		Where(
			paymentauditlog.OrderIDEQ(strconv.FormatInt(f.order.ID, 10)),
			paymentauditlog.ActionEQ(action),
		).
		All(f.ctx)
	require.NoError(t, err)
	return logs
}

func TestHandleWebhookNotification_EasyPayUpstreamPendingRejects(t *testing.T) {
	f := newWebhookVerifyFixture(t, payment.TypeEasyPay, OrderStatusPending, &webhookVerifyQueryProvider{
		resp: &payment.QueryOrderResponse{
			TradeNo: "sub2_webhook_verify_order",
			Status:  payment.ProviderStatusPending,
		},
	})

	err := f.svc.HandleWebhookNotification(f.ctx, f.notification("EP-FORGED-1"), payment.TypeEasyPay)
	require.Error(t, err)
	require.ErrorIs(t, err, ErrPaymentUpstreamVerifyRejected)
	require.NotErrorIs(t, err, ErrOrderNotFound)
	require.Contains(t, err.Error(), upstreamVerifyReasonNotPaid)

	require.Equal(t, 1, f.provider.queryCalls)
	require.Equal(t, f.order.OutTradeNo, f.provider.lastQueryRef)

	reloaded := f.reloadOrder(t)
	require.Equal(t, OrderStatusPending, reloaded.Status)
	require.Empty(t, reloaded.PaymentTradeNo)
	require.Nil(t, reloaded.PaidAt)
	require.Equal(t, 0.0, f.userRepo.getByIDUser.Balance)
	require.Empty(t, f.redeemRepo.useCalls)

	logs := f.auditLogs(t, paymentAuditUpstreamVerifyRejected)
	require.Len(t, logs, 1)
	require.Contains(t, logs[0].Detail, upstreamVerifyReasonNotPaid)
	require.Contains(t, logs[0].Detail, "EP-FORGED-1")
	require.Empty(t, f.auditLogs(t, "ORDER_PAID"))

	// A provider retry of the same forged notification is rejected again
	// without duplicating the audit row (unique (order_id, action) in prod).
	err = f.svc.HandleWebhookNotification(f.ctx, f.notification("EP-FORGED-1"), payment.TypeEasyPay)
	require.ErrorIs(t, err, ErrPaymentUpstreamVerifyRejected)
	require.Len(t, f.auditLogs(t, paymentAuditUpstreamVerifyRejected), 1)
	require.Equal(t, OrderStatusPending, f.reloadOrder(t).Status)
}

func TestHandleWebhookNotification_EasyPayUpstreamAmountMismatchRejects(t *testing.T) {
	f := newWebhookVerifyFixture(t, payment.TypeEasyPay, OrderStatusPending, &webhookVerifyQueryProvider{
		resp: &payment.QueryOrderResponse{
			TradeNo: "EP-REAL-1",
			Status:  payment.ProviderStatusPaid,
			Amount:  1,
		},
	})

	err := f.svc.HandleWebhookNotification(f.ctx, f.notification("EP-REAL-1"), payment.TypeEasyPay)
	require.ErrorIs(t, err, ErrPaymentUpstreamVerifyRejected)
	require.Contains(t, err.Error(), upstreamVerifyReasonAmountMismatch)
	require.Equal(t, OrderStatusPending, f.reloadOrder(t).Status)
	require.Equal(t, 0.0, f.userRepo.getByIDUser.Balance)
	require.Len(t, f.auditLogs(t, paymentAuditUpstreamVerifyRejected), 1)
}

func TestHandleWebhookNotification_EasyPayUpstreamPaidFulfills(t *testing.T) {
	f := newWebhookVerifyFixture(t, payment.TypeEasyPay, OrderStatusPending, &webhookVerifyQueryProvider{
		resp: &payment.QueryOrderResponse{
			TradeNo: "EP-REAL-1",
			Status:  payment.ProviderStatusPaid,
			Amount:  88,
		},
	})

	err := f.svc.HandleWebhookNotification(f.ctx, f.notification("EP-REAL-1"), payment.TypeEasyPay)
	require.NoError(t, err)
	require.Equal(t, 1, f.provider.queryCalls)
	require.Equal(t, f.order.OutTradeNo, f.provider.lastQueryRef)

	reloaded := f.reloadOrder(t)
	require.Equal(t, OrderStatusCompleted, reloaded.Status)
	require.Equal(t, "EP-REAL-1", reloaded.PaymentTradeNo)
	require.Equal(t, 88.0, f.userRepo.getByIDUser.Balance)
	require.Len(t, f.redeemRepo.useCalls, 1)
	require.Len(t, f.auditLogs(t, paymentAuditUpstreamVerified), 1)
	require.Empty(t, f.auditLogs(t, paymentAuditUpstreamVerifyRejected))

	// Duplicate notification for the now-completed order skips the upstream
	// query and is handled idempotently (no second credit).
	err = f.svc.HandleWebhookNotification(f.ctx, f.notification("EP-REAL-1"), payment.TypeEasyPay)
	require.NoError(t, err)
	require.Equal(t, 1, f.provider.queryCalls)
	require.Equal(t, 88.0, f.userRepo.getByIDUser.Balance)
	require.Len(t, f.redeemRepo.useCalls, 1)
}

func TestHandleWebhookNotification_EasyPayUpstreamQueryErrorRejectsByDefault(t *testing.T) {
	f := newWebhookVerifyFixture(t, payment.TypeEasyPay, OrderStatusPending, &webhookVerifyQueryProvider{
		err: errors.New("easypay query: unexpected response"),
	})

	err := f.svc.HandleWebhookNotification(f.ctx, f.notification("EP-REAL-2"), payment.TypeEasyPay)
	require.ErrorIs(t, err, ErrPaymentUpstreamVerifyRejected)
	require.Equal(t, 1, f.provider.queryCalls)

	reloaded := f.reloadOrder(t)
	require.Equal(t, OrderStatusPending, reloaded.Status)
	require.Empty(t, reloaded.PaymentTradeNo)
	require.Nil(t, reloaded.PaidAt)
	require.Equal(t, 0.0, f.userRepo.getByIDUser.Balance)
	require.Empty(t, f.redeemRepo.useCalls)

	logs := f.auditLogs(t, paymentAuditUpstreamVerifyUnavailable)
	require.Len(t, logs, 1)
	require.Contains(t, logs[0].Detail, "easypay query: unexpected response")
	require.Contains(t, logs[0].Detail, f.order.OutTradeNo)
	require.Empty(t, f.auditLogs(t, paymentAuditUpstreamVerifyRejected))
}

func TestHandleWebhookNotification_NonEasyPaySkipsUpstreamQuery(t *testing.T) {
	f := newWebhookVerifyFixture(t, payment.TypeAlipay, OrderStatusPending, &webhookVerifyQueryProvider{
		resp: &payment.QueryOrderResponse{Status: payment.ProviderStatusPending},
	})

	err := f.svc.HandleWebhookNotification(f.ctx, f.notification("ALIPAY-TRADE-1"), payment.TypeAlipay)
	require.NoError(t, err)
	require.Zero(t, f.provider.queryCalls, "non-EasyPay webhooks must not trigger the upstream re-query")
	require.Equal(t, OrderStatusCompleted, f.reloadOrder(t).Status)
	require.Empty(t, f.auditLogs(t, paymentAuditUpstreamVerified))
}

func TestHandleWebhookNotification_EasyPayTradeNoReusedRejects(t *testing.T) {
	f := newWebhookVerifyFixture(t, payment.TypeEasyPay, OrderStatusPending, &webhookVerifyQueryProvider{
		resp: &payment.QueryOrderResponse{
			TradeNo: "EP-USED-1",
			Status:  payment.ProviderStatusPaid,
			Amount:  88,
		},
	})

	other, err := f.client.PaymentOrder.Create().
		SetUserID(f.order.UserID).
		SetUserEmail(f.order.UserEmail).
		SetUserName(f.order.UserName).
		SetAmount(88).
		SetPayAmount(88).
		SetFeeRate(0).
		SetRechargeCode("WEBHOOK-VERIFY-OTHER").
		SetOutTradeNo("sub2_webhook_verify_other").
		SetPaymentType(payment.TypeEasyPay).
		SetPaymentTradeNo("EP-USED-1").
		SetOrderType(payment.OrderTypeBalance).
		SetStatus(OrderStatusCompleted).
		SetExpiresAt(time.Now().Add(time.Hour)).
		SetClientIP("127.0.0.1").
		SetSrcHost("api.example.com").
		Save(f.ctx)
	require.NoError(t, err)

	err = f.svc.HandleWebhookNotification(f.ctx, f.notification("EP-USED-1"), payment.TypeEasyPay)
	require.ErrorIs(t, err, ErrPaymentUpstreamVerifyRejected)
	require.Zero(t, f.provider.queryCalls, "trade_no reuse is rejected before querying upstream")

	reloaded := f.reloadOrder(t)
	require.Equal(t, OrderStatusPending, reloaded.Status)
	require.Equal(t, 0.0, f.userRepo.getByIDUser.Balance)

	logs := f.auditLogs(t, paymentAuditTradeNoReused)
	require.Len(t, logs, 1)
	require.Contains(t, logs[0].Detail, "EP-USED-1")
	require.Contains(t, logs[0].Detail, strconv.FormatInt(other.ID, 10))
}

func TestHandleWebhookNotification_EasyPayUnknownOrderReturnsNotFound(t *testing.T) {
	f := newWebhookVerifyFixture(t, payment.TypeEasyPay, OrderStatusPending, nil)

	err := f.svc.HandleWebhookNotification(f.ctx, &payment.PaymentNotification{
		TradeNo: "EP-UNKNOWN",
		OrderID: "sub2_webhook_verify_missing",
		Amount:  88,
		Status:  payment.NotificationStatusSuccess,
	}, payment.TypeEasyPay)
	require.ErrorIs(t, err, ErrOrderNotFound)
	require.NotErrorIs(t, err, ErrPaymentUpstreamVerifyRejected)
	require.Zero(t, f.provider.queryCalls)
}

func TestHandleWebhookNotification_NilAndNonSuccessSkipVerification(t *testing.T) {
	f := newWebhookVerifyFixture(t, payment.TypeEasyPay, OrderStatusPending, nil)

	require.NoError(t, f.svc.HandleWebhookNotification(f.ctx, nil, payment.TypeEasyPay))
	require.NoError(t, f.svc.HandleWebhookNotification(f.ctx, &payment.PaymentNotification{
		OrderID: f.order.OutTradeNo,
		Status:  "failed",
	}, payment.TypeEasyPay))
	require.Zero(t, f.provider.queryCalls)
	require.Equal(t, OrderStatusPending, f.reloadOrder(t).Status)
}
