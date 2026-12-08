//go:build unit

package service

import (
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func secondTradeClaimOrder(t *testing.T, f *webhookVerifyFixture) *dbent.PaymentOrder {
	t.Helper()
	o, err := f.client.PaymentOrder.Create().SetUserID(f.order.UserID).SetUserEmail("claim@example.com").SetUserName("claim").SetAmount(88).SetPayAmount(88).SetFeeRate(0).SetRechargeCode("CLAIM-SECOND").SetOutTradeNo("sub2_claim_second").SetPaymentType(payment.TypeEasyPay).SetPaymentTradeNo("").SetOrderType(payment.OrderTypeBalance).SetStatus(OrderStatusPending).SetExpiresAt(time.Now().Add(time.Hour)).SetClientIP("127.0.0.1").SetSrcHost("example.com").Save(f.ctx)
	require.NoError(t, err)
	return o
}

func TestEasyPayActiveQueryCannotReuseTradeNo(t *testing.T) {
	f := newWebhookVerifyFixture(t, payment.TypeEasyPay, OrderStatusPending, &webhookVerifyQueryProvider{resp: &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, Amount: 88, TradeNo: "EP-SHARED"}})
	other := secondTradeClaimOrder(t, f)
	require.NoError(t, f.svc.claimEasyPayTradeNo(f.ctx, other.ID, "EP-SHARED"))
	f.svc.reconcilePaid(f.ctx, f.order)
	current, err := f.client.PaymentOrder.Get(f.ctx, f.order.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusPending, current.Status)
	require.Empty(t, current.PaymentTradeNo)
	require.Empty(t, f.redeemRepo.useCalls)
	require.Zero(t, f.userRepo.getByIDUser.Balance)
	require.ErrorIs(t, f.svc.HandlePaymentNotification(f.ctx, &payment.PaymentNotification{OrderID: f.order.OutTradeNo, TradeNo: "EP-SHARED", Amount: 88, Status: payment.NotificationStatusSuccess}, payment.TypeEasyPay), ErrPaymentUpstreamVerifyRejected)
}

func TestEasyPayTradeClaimConcurrentOrdersAndIdempotency(t *testing.T) {
	f := newWebhookVerifyFixture(t, payment.TypeEasyPay, OrderStatusPending, nil)
	other := secondTradeClaimOrder(t, f)
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, id := range []int64{f.order.ID, other.ID} {
		wg.Add(1)
		go func(id int64) { defer wg.Done(); <-start; errs <- f.svc.claimEasyPayTradeNo(f.ctx, id, "EP-RACE") }(id)
	}
	close(start)
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, ErrPaymentUpstreamVerifyRejected, "loser must be rejected as reuse, not fail on an unrelated database error")
		}
	}
	require.Equal(t, 1, successes)
	orders, err := f.client.PaymentOrder.Query().All(f.ctx)
	require.NoError(t, err)
	claims := 0
	for _, o := range orders {
		if o.PaymentTradeNo == "EP-RACE" {
			claims++
			require.NoError(t, f.svc.claimEasyPayTradeNo(f.ctx, o.ID, "EP-RACE"))
			require.ErrorIs(t, f.svc.claimEasyPayTradeNo(f.ctx, o.ID, "EP-OTHER"), ErrPaymentUpstreamVerifyRejected)
		}
	}
	require.Equal(t, 1, claims)
}

func TestEasyPayTradeClaimPreservesExpiryAndExactIDs(t *testing.T) {
	f := newWebhookVerifyFixture(t, payment.TypeEasyPay, OrderStatusExpired, nil)
	before, err := f.client.PaymentOrder.Get(f.ctx, f.order.ID)
	require.NoError(t, err)
	require.NoError(t, f.svc.claimEasyPayTradeNo(f.ctx, f.order.ID, "EP-EXACT"))
	after, err := f.client.PaymentOrder.Get(f.ctx, f.order.ID)
	require.NoError(t, err)
	require.Equal(t, before.UpdatedAt, after.UpdatedAt)
	other := secondTradeClaimOrder(t, f)
	require.NoError(t, f.svc.claimEasyPayTradeNo(f.ctx, other.ID, "EP-EXACT-suffix"))
	require.ErrorIs(t, f.svc.claimEasyPayTradeNo(f.ctx, other.ID, ""), ErrPaymentUpstreamVerifyRejected)
}

func TestEasyPayWebhookRejectsInvalidUpstreamAmountBeforeCredit(t *testing.T) {
	for _, amount := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Run(fmt.Sprint(amount), func(t *testing.T) {
			f := newWebhookVerifyFixture(t, payment.TypeEasyPay, OrderStatusPending, &webhookVerifyQueryProvider{resp: &payment.QueryOrderResponse{Status: payment.ProviderStatusPaid, Amount: amount, TradeNo: "EP-INVALID"}})
			err := f.svc.HandleWebhookNotification(f.ctx, &payment.PaymentNotification{OrderID: f.order.OutTradeNo, TradeNo: "EP-INVALID", Amount: 88, Status: payment.NotificationStatusSuccess}, payment.TypeEasyPay)
			require.ErrorIs(t, err, ErrPaymentUpstreamVerifyRejected)
			current, err := f.client.PaymentOrder.Get(f.ctx, f.order.ID)
			require.NoError(t, err)
			require.Equal(t, OrderStatusPending, current.Status)
			require.Empty(t, current.PaymentTradeNo)
			require.Empty(t, f.redeemRepo.useCalls)
			require.Zero(t, f.userRepo.getByIDUser.Balance)
		})
	}
}
