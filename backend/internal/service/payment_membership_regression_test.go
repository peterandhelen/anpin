//go:build unit

package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestMembershipCancelManualPersistsAutomaticTier(t *testing.T) {
	for _, total := range []float64{10, 120, 500} {
		t.Run(fmt.Sprintf("total_%.0f", total), func(t *testing.T) {
			stale := int64(2)
			u := &User{ID: 42, Email: "m@example.com", TotalRecharged: total, MembershipTierID: &stale, MembershipTierName: "Old Gold", MembershipTierManual: true}
			svc, repo := newMembershipUpdateTestService(t, u, true)
			manual := false
			got, err := svc.UpdateUser(context.Background(), 42, &UpdateUserInput{MembershipTierManual: &manual})
			require.NoError(t, err)
			require.True(t, repo.lastFields.MembershipTierID)
			require.True(t, repo.lastFields.MembershipTierName)
			if total < 50 {
				require.Nil(t, got.MembershipTierID)
				require.Empty(t, got.MembershipTierName)
			} else if total < 200 {
				require.Equal(t, int64Ptr(1), got.MembershipTierID)
				require.Equal(t, "Silver", got.MembershipTierName)
			} else {
				require.Equal(t, int64Ptr(2), got.MembershipTierID)
				require.Equal(t, "Gold", got.MembershipTierName)
			}
		})
	}
}

func TestMembershipQuoteResolvesCurrentThresholds(t *testing.T) {
	ctx := context.Background()
	client := newPaymentOrderLifecycleTestClient(t)
	_, err := client.ExecContext(ctx, `UPDATE membership_tiers SET recharge_multiplier=1.02 WHERE id=1`)
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, `UPDATE membership_tiers SET recharge_multiplier=1.05 WHERE id=2`)
	require.NoError(t, err)
	svc := &PaymentService{entClient: client}
	u := &User{ID: 42, TotalRecharged: 120, MembershipTierID: int64Ptr(2), MembershipTierName: "Old Gold"}
	cfg := &PaymentConfig{BalanceRechargeMultiplier: 1.25}
	require.Equal(t, 1.02, svc.resolveBalanceRechargeMultiplier(ctx, u, cfg))
	_, err = client.ExecContext(ctx, `UPDATE membership_tiers SET threshold_cny=100 WHERE id=2`)
	require.NoError(t, err)
	require.Equal(t, 1.05, svc.resolveBalanceRechargeMultiplier(ctx, u, cfg))
	_, err = client.ExecContext(ctx, `UPDATE membership_tiers SET enabled=false WHERE id=2`)
	require.NoError(t, err)
	require.Equal(t, 1.02, svc.resolveBalanceRechargeMultiplier(ctx, u, cfg))
	u.TotalRecharged = 0
	require.Equal(t, 1.25, svc.resolveBalanceRechargeMultiplier(ctx, u, cfg))
	u.MembershipTierManual = true
	require.Equal(t, 1.25, svc.resolveBalanceRechargeMultiplier(ctx, u, cfg))
	u.MembershipTierID = int64Ptr(1)
	require.Equal(t, 1.02, svc.resolveBalanceRechargeMultiplier(ctx, u, cfg))
	u.MembershipTierID = nil
	u.MembershipTierName = "silver"
	require.Equal(t, 1.02, svc.resolveBalanceRechargeMultiplier(ctx, u, cfg))
	u.MembershipExempt = true
	require.Equal(t, 1.25, svc.resolveBalanceRechargeMultiplier(ctx, u, cfg))
}

func TestMembershipForeignCurrencyCompletionDoesNotCountAsCNY(t *testing.T) {
	for _, currency := range []string{"USD", "JPY", "invalid", "", "CNY"} {
		t.Run(currency, func(t *testing.T) {
			ctx := context.Background()
			client := newPaymentConfigServiceTestClient(t)
			createPaymentFulfillmentMembershipTiers(t, ctx, client)
			order := createPaymentFulfillmentSubscriptionOrder(t, ctx, client, OrderStatusPaid, time.Now())
			order, err := client.PaymentOrder.UpdateOneID(order.ID).SetPayAmount(1000).SetOrderType(payment.OrderTypeBalance).SetProviderSnapshot(map[string]any{"currency": currency}).Save(ctx)
			require.NoError(t, err)
			_, err = client.User.UpdateOneID(order.UserID).SetTotalRecharged(40).Save(ctx)
			require.NoError(t, err)
			redeemRepo := &paymentFulfillmentRedeemRepo{}
			credited := 0.0
			userRepo := &mockUserRepo{getByIDUser: &User{ID: order.UserID}}
			userRepo.updateBalanceFn = func(_ context.Context, id int64, amount float64) error {
				require.Equal(t, order.UserID, id)
				credited += amount
				return nil
			}
			cache := &paymentFulfillmentRedeemCacheStub{}
			redeemService := NewRedeemService(redeemRepo, userRepo, nil, cache, nil, client, nil, nil)
			svc := &PaymentService{entClient: client, redeemService: redeemService, userRepo: userRepo}
			require.NoError(t, svc.ExecuteBalanceFulfillment(ctx, order.ID))
			require.NoError(t, svc.ExecuteBalanceFulfillment(ctx, order.ID))
			require.Equal(t, order.Amount, credited, "balance must be credited once even when CNY progress is unavailable")
			got, err := client.User.Get(ctx, order.UserID)
			require.NoError(t, err)
			if currency == "CNY" {
				require.Equal(t, float64(1040), got.TotalRecharged)
				require.Equal(t, int64Ptr(2), got.MembershipTierID)
			} else {
				require.Equal(t, float64(40), got.TotalRecharged)
				require.Nil(t, got.MembershipTierID)
			}
			completed, err := client.PaymentOrder.Get(ctx, order.ID)
			require.NoError(t, err)
			require.Equal(t, OrderStatusCompleted, completed.Status)
		})
	}
}
