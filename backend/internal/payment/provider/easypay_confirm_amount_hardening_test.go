package provider

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"testing"
)

func TestEasyPayConfirmNotificationRejectsInvalidAmounts(t *testing.T) {
	for _, amount := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		t.Run(fmt.Sprint(amount), func(t *testing.T) {
			// Equal malformed values must never become payment proof, even when
			// subtraction yields NaN and a tolerance comparison would return false.
			body := fmt.Sprintf(`{"code":1,"status":1,"money":%q,"trade_no":"2026101600001"}`, fmt.Sprint(amount))
			p, _ := newConfirmTestEasyPay(t, body, http.StatusOK)
			n := confirmTestNotification()
			n.Amount = amount
			if err := p.ConfirmNotification(context.Background(), n); err == nil {
				t.Fatal("invalid amounts accepted as payment confirmation")
			}
			n.Amount = 10
			if err := p.ConfirmNotification(context.Background(), n); err == nil {
				t.Fatal("invalid upstream amount accepted")
			}
			valid, _ := newConfirmTestEasyPay(t, `{"code":1,"status":1,"money":"10","trade_no":"2026101600001"}`, http.StatusOK)
			n.Amount = amount
			if err := valid.ConfirmNotification(context.Background(), n); err == nil {
				t.Fatal("invalid notification amount accepted")
			}
		})
	}
}
