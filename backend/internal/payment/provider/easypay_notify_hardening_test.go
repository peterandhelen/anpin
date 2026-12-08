//go:build unit

package provider

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
)

// Regression tests for Wei-Shaw/sub2api#7875 (comment 6013526181) and #7881:
// EasyPay signs sorted "k=v&k=v" + pkey without escaping values, and in popup
// (submit.php) mode the order-creation signature is visible to the payer. A
// forged "payment success" notification could reuse that signature by
// re-splitting the signed string at different '&' boundaries.

const (
	easyPayTestPID       = "1000"
	easyPayTestPKey      = "MERCHANT_SECRET_KEY"
	easyPayTestAPIBase   = "https://pay.example.com"
	easyPayTestNotifyURL = "https://site.example.com/api/v1/payment/webhook/easypay"
	easyPayTestReturnURL = "https://site.example.com/payment/result"
	// injectedReturnURL is what a vulnerable CanonicalizeReturnURL /
	// buildPaymentReturnURL produced for a payer-supplied
	// "?trade_status=TRADE_SUCCESS" query.
	easyPayInjectedReturnURL = "https://site.example.com/payment/result?order_id=99&out_trade_no=ORDER123&status=success&trade_status=TRADE_SUCCESS"
	easyPayReturnURLPrefix   = "https://site.example.com/payment/result?order_id=99&out_trade_no=ORDER123&status=success"
)

func newEasyPayNotifyTestProvider() *EasyPay {
	return &EasyPay{config: map[string]string{
		"pid":       easyPayTestPID,
		"pkey":      easyPayTestPKey,
		"apiBase":   easyPayTestAPIBase,
		"notifyUrl": easyPayTestNotifyURL,
	}}
}

// easyPayPoCCreateParams is the parameter set createRedirectPayment signs for
// an order whose return_url carries the injected trade_status.
func easyPayPoCCreateParams() map[string]string {
	return map[string]string{
		"pid":          easyPayTestPID,
		"type":         "alipay",
		"out_trade_no": "ORDER123",
		"notify_url":   easyPayTestNotifyURL,
		"return_url":   easyPayInjectedReturnURL,
		"name":         "balance recharge",
		"money":        "650.00",
	}
}

func parsedNotifyParams(t *testing.T, rawBody string) map[string]string {
	t.Helper()
	values, err := url.ParseQuery(rawBody)
	if err != nil {
		t.Fatalf("ParseQuery(%q): %v", rawBody, err)
	}
	params := make(map[string]string, len(values))
	for k := range values {
		params[k] = values.Get(k)
	}
	return params
}

func assertEasyPayNotifyRejected(t *testing.T, e *EasyPay, rawBody string, wantErrSubstr string) {
	t.Helper()
	notification, err := e.VerifyNotification(context.Background(), rawBody, nil)
	if err == nil {
		t.Fatalf("VerifyNotification accepted forged/invalid body %q: %+v", rawBody, notification)
	}
	if notification != nil {
		t.Fatalf("VerifyNotification returned notification alongside error %v: %+v", err, notification)
	}
	if wantErrSubstr != "" && !strings.Contains(err.Error(), wantErrSubstr) {
		t.Fatalf("error = %q, want it to mention %q", err.Error(), wantErrSubstr)
	}
}

// signedEasyPayNotify builds a notification body signed correctly with pkey,
// exactly as a genuine EasyPay server would.
func signedEasyPayNotify(params map[string]string, pkey string) string {
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	q.Set("sign", easyPaySign(params, pkey))
	q.Set("sign_type", signTypeMD5)
	return q.Encode()
}

func genuineEasyPayNotifyParams() map[string]string {
	return map[string]string{
		"pid":          easyPayTestPID,
		"trade_no":     "2024052012345678",
		"out_trade_no": "ORDER123",
		"type":         "alipay",
		"name":         "balance recharge",
		"money":        "650.00",
		"trade_status": tradeStatusSuccess,
	}
}

func TestEasyPayNotifyRejectsIssuePoC(t *testing.T) {
	t.Parallel()

	e := newEasyPayNotifyTestProvider()
	createParams := easyPayPoCCreateParams()
	sign := easyPaySign(createParams, e.config["pkey"])

	cb := url.Values{}
	cb.Set("pid", easyPayTestPID)
	cb.Set("type", "alipay")
	cb.Set("out_trade_no", "ORDER123")
	cb.Set("notify_url", e.config["notifyUrl"])
	cb.Set("name", "balance recharge")
	cb.Set("money", "650.00")
	cb.Set("return_url", easyPayReturnURLPrefix)
	rawCallback := cb.Encode() + "&trade_status=TRADE_SUCCESS" + "&sign=" + sign + "&sign_type=MD5"

	// Precondition: the forged body really reproduces the creation signature,
	// so only the structural checks can stop it.
	if got := easyPaySign(parsedNotifyParams(t, rawCallback), e.config["pkey"]); got != sign {
		t.Fatalf("PoC precondition failed: forged params sign %q != creation sign %q", got, sign)
	}

	assertEasyPayNotifyRejected(t, e, rawCallback, "notify_url")
}

func TestEasyPayNotifyRejectsPIDSmugglingVariant(t *testing.T) {
	t.Parallel()

	createParams := easyPayPoCCreateParams()
	sign := easyPaySign(createParams, easyPayTestPKey)

	// Only whitelisted keys: notify_url hides in name, return_url hides in pid.
	cb := url.Values{}
	cb.Set("money", "650.00")
	cb.Set("name", "balance recharge&notify_url="+easyPayTestNotifyURL)
	cb.Set("out_trade_no", "ORDER123")
	cb.Set("pid", easyPayTestPID+"&return_url="+easyPayReturnURLPrefix)
	cb.Set("type", "alipay")
	rawCallback := cb.Encode() + "&trade_status=TRADE_SUCCESS" + "&sign=" + sign + "&sign_type=MD5"

	params := parsedNotifyParams(t, rawCallback)
	for k := range params {
		if !easyPayNotifyAllowedParams[k] {
			t.Fatalf("variant precondition failed: key %q is outside the whitelist", k)
		}
	}
	if got := easyPaySign(params, easyPayTestPKey); got != sign {
		t.Fatalf("variant precondition failed: forged params sign %q != creation sign %q", got, sign)
	}

	t.Run("configured pid", func(t *testing.T) {
		t.Parallel()
		assertEasyPayNotifyRejected(t, newEasyPayNotifyTestProvider(), rawCallback, "pid")
	})
	t.Run("no configured pid still rejected by structural check", func(t *testing.T) {
		t.Parallel()
		e := newEasyPayNotifyTestProvider()
		e.config["pid"] = ""
		assertEasyPayNotifyRejected(t, e, rawCallback, "pid")
	})
}

func TestEasyPayNotifyRejectsReplayedPopupPayURL(t *testing.T) {
	t.Parallel()

	provider, err := NewEasyPay("test-instance", map[string]string{
		"pid":         easyPayTestPID,
		"pkey":        easyPayTestPKey,
		"apiBase":     easyPayTestAPIBase,
		"notifyUrl":   easyPayTestNotifyURL,
		"returnUrl":   easyPayTestReturnURL,
		"paymentMode": paymentModePopup,
	})
	if err != nil {
		t.Fatalf("NewEasyPay: %v", err)
	}

	for _, tc := range []struct {
		name      string
		returnURL string
		isMobile  bool
	}{
		{name: "injected return url", returnURL: easyPayInjectedReturnURL},
		{name: "injected return url mobile", returnURL: easyPayInjectedReturnURL, isMobile: true},
		{name: "server built return url", returnURL: easyPayTestReturnURL + "?order_id=99&out_trade_no=ORDER123&resume_token=tok&status=success"},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			resp, err := provider.CreatePayment(context.Background(), payment.CreatePaymentRequest{
				OrderID:     "ORDER123",
				Amount:      "650.00",
				PaymentType: payment.TypeAlipay,
				Subject:     "balance recharge",
				ReturnURL:   tc.returnURL,
				IsMobile:    tc.isMobile,
			})
			if err != nil {
				t.Fatalf("CreatePayment: %v", err)
			}
			payURL, err := url.Parse(resp.PayURL)
			if err != nil {
				t.Fatalf("parse PayURL %q: %v", resp.PayURL, err)
			}
			if !strings.HasSuffix(payURL.Path, "/submit.php") {
				t.Fatalf("PayURL %q is not a submit.php redirect", resp.PayURL)
			}

			replay := payURL.RawQuery
			assertEasyPayNotifyRejected(t, provider, replay, "")
			assertEasyPayNotifyRejected(t, provider, replay+"&trade_status=TRADE_SUCCESS", "")

			if tc.returnURL != easyPayInjectedReturnURL {
				return
			}
			// Re-split the exposed signature the way the PoC does.
			q := payURL.Query()
			sign := q.Get("sign")
			q.Del("sign")
			q.Del("sign_type")
			q.Set("return_url", easyPayReturnURLPrefix)
			split := q.Encode() + "&trade_status=TRADE_SUCCESS&sign=" + sign + "&sign_type=MD5"
			if got := easyPaySign(parsedNotifyParams(t, split), easyPayTestPKey); got != sign {
				t.Fatalf("replay precondition failed: split params sign %q != exposed sign %q", got, sign)
			}
			assertEasyPayNotifyRejected(t, provider, split, "")
		})
	}
}

func TestEasyPayNotifyAcceptsGenuineCallbacks(t *testing.T) {
	t.Parallel()

	e := newEasyPayNotifyTestProvider()

	t.Run("plain success", func(t *testing.T) {
		t.Parallel()
		body := signedEasyPayNotify(genuineEasyPayNotifyParams(), easyPayTestPKey)
		n, err := e.VerifyNotification(context.Background(), body, nil)
		if err != nil {
			t.Fatalf("VerifyNotification rejected genuine callback: %v", err)
		}
		if n.Status != payment.ProviderStatusSuccess {
			t.Fatalf("Status = %q, want %q", n.Status, payment.ProviderStatusSuccess)
		}
		if n.Amount != 650 {
			t.Fatalf("Amount = %v, want 650", n.Amount)
		}
		if n.TradeNo != "2024052012345678" {
			t.Fatalf("TradeNo = %q", n.TradeNo)
		}
		if n.OrderID != "ORDER123" {
			t.Fatalf("OrderID = %q", n.OrderID)
		}
		if n.RawData != body {
			t.Fatalf("RawData = %q, want raw body", n.RawData)
		}
		if n.Metadata["pid"] != easyPayTestPID {
			t.Fatalf("Metadata pid = %q", n.Metadata["pid"])
		}
	})

	t.Run("with param", func(t *testing.T) {
		t.Parallel()
		params := genuineEasyPayNotifyParams()
		params["param"] = "checkout-uid-7"
		n, err := e.VerifyNotification(context.Background(), signedEasyPayNotify(params, easyPayTestPKey), nil)
		if err != nil {
			t.Fatalf("VerifyNotification rejected genuine callback with param: %v", err)
		}
		if n.Status != payment.ProviderStatusSuccess || n.Amount != 650 || n.OrderID != "ORDER123" {
			t.Fatalf("unexpected notification: %+v", n)
		}
	})

	t.Run("name containing ampersand", func(t *testing.T) {
		t.Parallel()
		params := genuineEasyPayNotifyParams()
		params["name"] = "VIP & more=1"
		n, err := e.VerifyNotification(context.Background(), signedEasyPayNotify(params, easyPayTestPKey), nil)
		if err != nil {
			t.Fatalf("VerifyNotification rejected genuine callback with '&' in name: %v", err)
		}
		if n.Status != payment.ProviderStatusSuccess || n.TradeNo != "2024052012345678" {
			t.Fatalf("unexpected notification: %+v", n)
		}
	})

	t.Run("integer money", func(t *testing.T) {
		t.Parallel()
		params := genuineEasyPayNotifyParams()
		params["money"] = "650"
		n, err := e.VerifyNotification(context.Background(), signedEasyPayNotify(params, easyPayTestPKey), nil)
		if err != nil {
			t.Fatalf("VerifyNotification rejected integer money: %v", err)
		}
		if n.Amount != 650 {
			t.Fatalf("Amount = %v, want 650", n.Amount)
		}
	})
}

func TestEasyPayNotifyNonSuccessStatusStillVerifies(t *testing.T) {
	t.Parallel()

	e := newEasyPayNotifyTestProvider()
	params := genuineEasyPayNotifyParams()
	params["trade_status"] = "WAIT_BUYER_PAY"
	params["trade_no"] = ""

	n, err := e.VerifyNotification(context.Background(), signedEasyPayNotify(params, easyPayTestPKey), nil)
	if err != nil {
		t.Fatalf("VerifyNotification rejected non-success callback: %v", err)
	}
	if n.Status != payment.ProviderStatusFailed {
		t.Fatalf("Status = %q, want %q", n.Status, payment.ProviderStatusFailed)
	}
	if n.OrderID != "ORDER123" || n.TradeNo != "" {
		t.Fatalf("unexpected notification: %+v", n)
	}
}

func TestEasyPayNotifyRejectsNonWhitelistedKeys(t *testing.T) {
	t.Parallel()

	e := newEasyPayNotifyTestProvider()
	for _, extra := range []struct{ key, value string }{
		{"device", ""},
		{"return_url", ""},
		{"notify_url", ""},
		{"foo", "bar"},
		{"return_url", easyPayReturnURLPrefix},
		{"clientip", "127.0.0.1"},
	} {
		extra := extra
		t.Run(extra.key+"="+extra.value, func(t *testing.T) {
			t.Parallel()
			params := genuineEasyPayNotifyParams()
			params[extra.key] = extra.value
			// Signature is correct for the body, so only the whitelist rejects it.
			assertEasyPayNotifyRejected(t, e, signedEasyPayNotify(params, easyPayTestPKey), extra.key)
		})
	}

	t.Run("empty key", func(t *testing.T) {
		t.Parallel()
		body := signedEasyPayNotify(genuineEasyPayNotifyParams(), easyPayTestPKey) + "&=x"
		assertEasyPayNotifyRejected(t, e, body, "")
	})
}

func TestEasyPayNotifyRejectsDuplicateKeys(t *testing.T) {
	t.Parallel()

	e := newEasyPayNotifyTestProvider()
	body := signedEasyPayNotify(genuineEasyPayNotifyParams(), easyPayTestPKey)
	for _, dup := range []string{
		"&money=650.00",
		"&trade_status=WAIT_BUYER_PAY",
		"&out_trade_no=ORDER999",
		"&sign=00000000000000000000000000000000",
		"&name=",
	} {
		dup := dup
		t.Run(dup, func(t *testing.T) {
			t.Parallel()
			assertEasyPayNotifyRejected(t, e, body+dup, "duplicate")
		})
	}
}

func TestEasyPayNotifyRejectsInvalidFields(t *testing.T) {
	t.Parallel()

	e := newEasyPayNotifyTestProvider()
	tests := []struct {
		name    string
		mutate  func(map[string]string)
		wantErr string
	}{
		{name: "success without trade_no", mutate: func(p map[string]string) { delete(p, "trade_no") }, wantErr: "trade_no"},
		{name: "success with empty trade_no", mutate: func(p map[string]string) { p["trade_no"] = "" }, wantErr: "trade_no"},
		{name: "success with blank trade_no", mutate: func(p map[string]string) { p["trade_no"] = "   " }, wantErr: "trade_no"},
		{name: "pid mismatch", mutate: func(p map[string]string) { p["pid"] = "2000" }, wantErr: "pid"},
		{name: "pid missing", mutate: func(p map[string]string) { delete(p, "pid") }, wantErr: "pid"},
		{name: "money with ampersand", mutate: func(p map[string]string) { p["money"] = "650.00&x" }, wantErr: "money"},
		{name: "money with equals", mutate: func(p map[string]string) { p["money"] = "650.00=x" }, wantErr: "money"},
		{name: "money abc", mutate: func(p map[string]string) { p["money"] = "abc" }, wantErr: "money"},
		{name: "money zero", mutate: func(p map[string]string) { p["money"] = "0" }, wantErr: "money"},
		{name: "money zero decimal", mutate: func(p map[string]string) { p["money"] = "0.00" }, wantErr: "money"},
		{name: "money negative", mutate: func(p map[string]string) { p["money"] = "-1" }, wantErr: "money"},
		{name: "money exponent", mutate: func(p map[string]string) { p["money"] = "1e3" }, wantErr: "money"},
		{name: "money trailing dot", mutate: func(p map[string]string) { p["money"] = "650." }, wantErr: "money"},
		{name: "money padded", mutate: func(p map[string]string) { p["money"] = " 650.00" }, wantErr: "money"},
		{name: "money missing", mutate: func(p map[string]string) { delete(p, "money") }, wantErr: "money"},
		{name: "out_trade_no missing", mutate: func(p map[string]string) { delete(p, "out_trade_no") }, wantErr: "out_trade_no"},
		{name: "out_trade_no empty", mutate: func(p map[string]string) { p["out_trade_no"] = "" }, wantErr: "out_trade_no"},
		{name: "out_trade_no with ampersand", mutate: func(p map[string]string) { p["out_trade_no"] = "ORDER123&pid=1000" }, wantErr: "out_trade_no"},
		{name: "trade_no with equals", mutate: func(p map[string]string) { p["trade_no"] = "2024=1" }, wantErr: "trade_no"},
		{name: "type with ampersand", mutate: func(p map[string]string) { p["type"] = "alipay&x=1" }, wantErr: "type"},
		{name: "trade_status with ampersand", mutate: func(p map[string]string) { p["trade_status"] = "TRADE_SUCCESS&x=1" }, wantErr: "trade_status"},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			params := genuineEasyPayNotifyParams()
			tt.mutate(params)
			assertEasyPayNotifyRejected(t, e, signedEasyPayNotify(params, easyPayTestPKey), tt.wantErr)
		})
	}
}

func TestEasyPayNotifyRejectsMissingOrWrongSign(t *testing.T) {
	t.Parallel()

	e := newEasyPayNotifyTestProvider()
	q := url.Values{}
	for k, v := range genuineEasyPayNotifyParams() {
		q.Set(k, v)
	}
	assertEasyPayNotifyRejected(t, e, q.Encode(), "sign")

	q.Set("sign", "00000000000000000000000000000000")
	q.Set("sign_type", signTypeMD5)
	assertEasyPayNotifyRejected(t, e, q.Encode(), "signature")

	// Correct signature under a different key is still rejected.
	assertEasyPayNotifyRejected(t, e, signedEasyPayNotify(genuineEasyPayNotifyParams(), "WRONG_KEY"), "signature")
}
