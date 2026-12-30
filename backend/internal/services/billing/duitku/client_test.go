package duitku

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/laravel-paas/backend/internal/services/billing/gateway"
	"github.com/laravel-paas/shared/models"
)

type duitkuTransport func(*http.Request) (int, string)

func (fn duitkuTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	code, body := fn(req)
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
}

const (
	duitkuCheckout = "https://app-sandbox.duitku.com/redirect_checkout?reference=D123ref"
	duitkuOrigin   = "https://runara.example"
)

func TestCheckoutURL(t *testing.T) {
	if got := CheckoutURL("D123ref"); got != duitkuCheckout || !ValidPaymentURL(got, "D123ref") {
		t.Fatalf("unexpected recovered checkout URL %q", got)
	}
	if CheckoutURL("D123ref&reference=other") != "" {
		t.Fatal("accepted invalid reference")
	}
}

func TestDuitkuSandboxRequests(t *testing.T) {
	c := NewClient("D123", "sandbox-test")
	c.httpClient.Transport = duitkuTransport(func(r *http.Request) (int, string) {
		switch r.Method + " " + r.URL.String() {
		case "POST https://api-sandbox.duitku.com/api/merchant/createInvoice":
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(body), "/return?a=1&b=2") || strings.HasSuffix(string(body), "\n") {
				t.Fatal("POP v2 requires compact JSON with literal query separators")
			}
			var invoice map[string]any
			if json.Unmarshal(body, &invoice) != nil || invoice["paymentAmount"] != 10000.0 ||
				invoice["merchantOrderId"] != "topup-1" || invoice["email"] != "tester@example.org" ||
				invoice["callbackUrl"] != duitkuOrigin+"/callback" || invoice["returnUrl"] != duitkuOrigin+"/return?a=1&b=2" ||
				invoice["productDetails"] == "" || invoice["paymentMethod"] != nil {
				t.Fatalf("unexpected invoice: %s", body)
			}
			ts := r.Header.Get("x-duitku-timestamp")
			mac := hmac.New(sha256.New, []byte("sandbox-test"))
			fmt.Fprintf(mac, "D123%s%x", ts, sha256.Sum256(body))
			if len(ts) != 13 || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("x-duitku-signature-version") != "2" ||
				r.Header.Get("x-duitku-merchantcode") != "D123" || r.Header.Get("x-duitku-signature") != fmt.Sprintf("%x", mac.Sum(nil)) {
				t.Fatal("invalid POP v2 headers")
			}
			return 200, `{"merchantCode":"D123","reference":"D123ref","statusCode":"00","paymentUrl":"` + duitkuCheckout + `"}`
		case "POST https://sandbox.duitku.com/webapi/api/merchant/transactionStatus":
			if r.ParseForm() != nil || r.PostForm.Get("merchantCode") != "D123" || r.PostForm.Get("merchantOrderId") != "topup-1" ||
				r.PostForm.Get("signature") != "caa8158de1daa83a47d4934b6b13801174b68f9baf5e04b296790c83030b2c12" {
				t.Fatal("invalid status form")
			}
			return 200, `{"merchantOrderId":"topup-1","reference":"D123ref","statusCode":"01","amount":"10000"}`
		default:
			t.Fatal("unexpected endpoint")
			return 404, ""
		}
	})

	invoice, err := c.CreateInvoice(context.Background(), "topup-1", 10000, "tester@example.org", duitkuOrigin+"/callback", duitkuOrigin+"/return?a=1&b=2")
	if err != nil || invoice.PaymentURL != duitkuCheckout || invoice.Reference != "D123ref" {
		t.Fatalf("create: %+v %v", invoice, err)
	}
	status, err := c.GetTransactionStatus(context.Background(), "topup-1")
	if err != nil || status != (Status{OrderID: "topup-1", Reference: "D123ref", StatusCode: "01", Amount: 10000}) {
		t.Fatalf("status: %+v %v", status, err)
	}
}

func TestDuitkuRejectsInvalidResponses(t *testing.T) {
	c := NewClient("D123", "sandbox-test")
	for _, raw := range []string{
		duitkuCheckout + "&reference=other", duitkuCheckout + "x",
		"http://app-sandbox.duitku.com/redirect_checkout?reference=D123ref",
		"https://app-sandbox.duitku.com@other.example/redirect_checkout?reference=D123ref",
		"https://app-sandbox.duitku.com.other.example/redirect_checkout?reference=D123ref",
		"https://app-sandbox.duitku.com/pay?reference=D123ref",
	} {
		if ValidPaymentURL(raw, "D123ref") {
			t.Errorf("accepted unexpected URL %s", raw)
		}
	}
	for _, body := range []string{
		`{"merchantOrderId":"other","reference":"D123ref","statusCode":"00","amount":10000}`,
		`{"merchantOrderId":"topup-1","reference":"D123ref","statusCode":"00","amount":-10}`,
		`{"merchantOrderId":"topup-1","reference":"D123ref","statusCode":"03","amount":10000}`,
		`{"merchantCode":"D999","reference":"D123ref","statusCode":"00","paymentUrl":"` + duitkuCheckout + `"}`,
		`{"merchantCode":"D123","reference":"D123ref","statusCode":"01","paymentUrl":"` + duitkuCheckout + `"}`,
		"malformed secret payload",
	} {
		c.httpClient.Transport = duitkuTransport(func(*http.Request) (int, string) { return 200, body })
		_, statusErr := c.GetTransactionStatus(context.Background(), "topup-1")
		_, createErr := c.CreateInvoice(context.Background(), "topup-1", 10000, "tester@example.org", duitkuOrigin+"/callback", duitkuOrigin+"/return")
		for _, err := range []error{statusErr, createErr} {
			if !errors.Is(err, gateway.ErrPaymentProvider) || strings.Contains(err.Error(), body) {
				t.Fatal("invalid response accepted or disclosed")
			}
		}
	}
}

func TestDuitkuCallbackV2(t *testing.T) {
	c := NewClient("D123", "sandbox-test")
	form := url.Values{
		"merchantCode": {"D123"}, "amount": {"010000"}, "merchantOrderId": {"topup-1"},
		"reference": {"D123ref"}, "paymentCode": {"QR"}, "resultCode": {"00"}, "publisherOrderId": {"publisher"},
		"signature": {"2fce98ecf04a281ebdadee8b8a3f74ea5c102e15436e3fb35e8baec75554d567"},
	}
	body := form.Encode()
	cb, err := c.VerifyCallback([]byte(body))
	if err != nil || cb != (Callback{OrderID: "topup-1", Reference: "D123ref", PaymentCode: "QR", ResultCode: "00", PublisherOrderID: "publisher", Amount: 10000}) {
		t.Fatalf("callback: %+v %v", cb, err)
	}
	for key := range form {
		for _, bad := range []string{body + "&" + key + "=duplicate", strings.Replace(body, key+"=", key+"=x", 1)} {
			if _, err := c.VerifyCallback([]byte(bad)); !errors.Is(err, gateway.ErrInvalidPaymentNotification) {
				t.Errorf("invalid field %s accepted", key)
			}
		}
	}
	form.Set("resultCode", "01")
	form.Set("signature", "79b1dd181466cca374edc8c2f17fb4908892ce2173a451dce57f9f17bf407754")
	if cb, err := c.VerifyCallback([]byte(form.Encode())); err != nil || cb.ResultCode != "01" {
		t.Errorf("failed payment notification: %v", err)
	}
	form.Set("resultCode", "00")
	form.Set("amount", "10.25")
	form.Set("signature", "09789a45f8e21aa9cad343c30c2a1fc6b59e19ed888f9ac4fca8f93b7dce56e5")
	if _, err := c.VerifyCallback([]byte(form.Encode())); !errors.Is(err, gateway.ErrInvalidPaymentNotification) {
		t.Fatal("accepted noninteger amount")
	}
}

func TestDuitkuRejectsUnsafeInvoiceInputBeforeRequest(t *testing.T) {
	c := NewClient("D123", "sandbox-test")
	c.httpClient.Transport = duitkuTransport(func(*http.Request) (int, string) {
		t.Error("request made with invalid invoice input")
		return 500, ""
	})
	for _, tc := range []struct {
		order, callbackURL, returnURL string
	}{
		{strings.Repeat("x", 51), duitkuOrigin, duitkuOrigin},
		{"topup-1", "http://runara.example", duitkuOrigin},
		{"topup-1", duitkuOrigin, "https://other.example"},
		{"topup-1", duitkuOrigin, "https://user@runara.example"},
		{"topup-1", duitkuOrigin, duitkuOrigin + "/" + strings.Repeat("x", 255)},
	} {
		_, err := c.CreateInvoice(context.Background(), tc.order, 10000, "tester@example.org", tc.callbackURL, tc.returnURL)
		if !errors.Is(err, gateway.ErrPaymentProvider) {
			t.Fatalf("invalid invoice accepted: %+v", tc)
		}
	}
}

func TestCode01DependsOnEndpoint(t *testing.T) {
	callback, err := (Callback{ResultCode: "01"}).TopupStatus()
	if err != nil || callback != models.TopupStatusFailed {
		t.Fatalf("callback: %s %v", callback, err)
	}
	inquiry, err := (Status{StatusCode: "01"}).TopupStatus()
	if err != nil || inquiry != models.TopupStatusPending {
		t.Fatalf("inquiry: %s %v", inquiry, err)
	}
}

func TestDuitkuRejection(t *testing.T) {
	c := NewClient("D123", "sandbox-test")
	for code, rejected := range map[int]bool{400: true, 401: true, 403: true, 422: true, 409: false, 404: false, 500: false, 200: false} {
		c.httpClient.Transport = duitkuTransport(func(*http.Request) (int, string) { return code, "{}" })
		_, err := c.CreateInvoice(context.Background(), "topup-1", 10000, "tester@example.org", duitkuOrigin+"/callback", duitkuOrigin+"/return")
		if err == nil || errors.Is(err, ErrRejected) != rejected {
			t.Fatalf("HTTP %d: %v", code, err)
		}
	}
}
