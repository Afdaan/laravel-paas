package duitku

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/laravel-paas/backend/internal/services/billing/gateway"
)

const ExpiryMinutes = 60

var ErrRejected = fmt.Errorf("%w: Duitku invoice rejected", gateway.ErrPaymentProvider)

type Gateway interface {
	CreateInvoice(ctx context.Context, orderID string, amount int64, email, callbackURL, returnURL string) (Invoice, error)
	GetTransactionStatus(ctx context.Context, orderID string) (Status, error)
	VerifyCallback(body []byte) (Callback, error)
}

type Invoice struct {
	Reference, PaymentURL string
}

type Status struct {
	OrderID, Reference, StatusCode string
	Amount                         int64
}

type Callback struct {
	OrderID, Reference, PaymentCode, ResultCode, PublisherOrderID string
	Amount                                                        int64
}

type Client struct {
	merchantCode, apiKey string
	httpClient           *http.Client
}

func NewClient(merchantCode, apiKey string) *Client {
	return &Client{
		merchantCode: strings.TrimSpace(merchantCode),
		apiKey:       strings.TrimSpace(apiKey),
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
			// Never forward signed requests to another endpoint.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (c *Client) configured() bool {
	return c != nil && c.merchantCode != "" && c.apiKey != "" && c.httpClient != nil
}

func (c *Client) signature(message string) string {
	mac := hmac.New(sha256.New, []byte(c.apiKey))
	mac.Write([]byte(c.merchantCode + message))
	return hex.EncodeToString(mac.Sum(nil))
}

func (c *Client) do(req *http.Request, result any) error {
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: Duitku request failed", gateway.ErrPaymentProvider)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if req.URL.Path == "/api/merchant/createInvoice" {
			switch resp.StatusCode {
			case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusUnprocessableEntity:
				return ErrRejected
			}
		}
		return fmt.Errorf("%w: Duitku HTTP %d", gateway.ErrPaymentProvider, resp.StatusCode)
	}
	const maxResponse = 64 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse || json.Unmarshal(data, result) != nil {
		return fmt.Errorf("%w: invalid Duitku response", gateway.ErrPaymentProvider)
	}
	return nil
}

func ValidPaymentURL(raw, reference string) bool {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.Host != "app-sandbox.duitku.com" || u.User != nil ||
		u.EscapedPath() != "/redirect_checkout" || u.Fragment != "" || !gateway.ValidOrderRef(reference) {
		return false
	}
	query, err := url.ParseQuery(u.RawQuery)
	return err == nil && len(query["reference"]) == 1 && query.Get("reference") == reference
}

func (c *Client) CreateInvoice(ctx context.Context, orderID string, amount int64, email, callbackURL, returnURL string) (Invoice, error) {
	if !c.configured() || !gateway.ValidOrderRef(orderID) || len(orderID) > 50 || amount <= 0 || strings.TrimSpace(email) == "" {
		return Invoice{}, ErrRejected
	}
	callback, err := url.Parse(callbackURL)
	if err != nil || len(callbackURL) > 255 || callback.Scheme != "https" || callback.Hostname() == "" || callback.User != nil {
		return Invoice{}, ErrRejected
	}
	redirect, err := url.Parse(returnURL)
	if err != nil || len(returnURL) > 255 || redirect.Scheme != "https" || redirect.Host != callback.Host || redirect.User != nil {
		return Invoice{}, ErrRejected
	}

	// POP v2 expects literal '&' in returnUrl and a compact body without Encode's newline.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(map[string]any{
		"expiryPeriod": ExpiryMinutes, "paymentAmount": amount, "merchantOrderId": orderID, "productDetails": "Runara top up",
		"email": email, "callbackUrl": callbackURL, "returnUrl": returnURL,
	}); err != nil {
		return Invoice{}, ErrRejected
	}
	body := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api-sandbox.duitku.com/api/merchant/createInvoice", bytes.NewReader(body))
	if err != nil {
		return Invoice{}, ErrRejected
	}
	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-duitku-merchantcode", c.merchantCode)
	req.Header.Set("x-duitku-timestamp", timestamp)
	req.Header.Set("x-duitku-signature-version", "2")
	req.Header.Set("x-duitku-signature", c.signature(timestamp+fmt.Sprintf("%x", sha256.Sum256(body))))

	var result struct {
		MerchantCode, Reference, PaymentURL, StatusCode string
	}
	if err := c.do(req, &result); err != nil {
		return Invoice{}, err
	}
	if result.StatusCode != "00" || result.MerchantCode != c.merchantCode || !ValidPaymentURL(result.PaymentURL, result.Reference) {
		return Invoice{}, fmt.Errorf("%w: invalid Duitku invoice", gateway.ErrPaymentProvider)
	}
	return Invoice{Reference: result.Reference, PaymentURL: result.PaymentURL}, nil
}

func (c *Client) GetTransactionStatus(ctx context.Context, orderID string) (Status, error) {
	if !c.configured() || !gateway.ValidOrderRef(orderID) || len(orderID) > 50 {
		return Status{}, gateway.ErrPaymentProvider
	}
	form := url.Values{
		"merchantCode": {c.merchantCode}, "merchantOrderId": {orderID}, "signature": {c.signature(orderID)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://sandbox.duitku.com/webapi/api/merchant/transactionStatus", strings.NewReader(form.Encode()))
	if err != nil {
		return Status{}, gateway.ErrPaymentProvider
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var result struct {
		MerchantOrderID, Reference, StatusCode string
		Amount                                 json.Number
	}
	if err := c.do(req, &result); err != nil {
		return Status{}, err
	}
	amount, err := result.Amount.Int64()
	if err != nil || amount <= 0 || result.MerchantOrderID != orderID || !gateway.ValidOrderRef(result.Reference) ||
		(result.StatusCode != "00" && result.StatusCode != "01" && result.StatusCode != "02") {
		return Status{}, fmt.Errorf("%w: invalid Duitku transaction status", gateway.ErrPaymentProvider)
	}
	return Status{OrderID: orderID, Reference: result.Reference, Amount: amount, StatusCode: result.StatusCode}, nil
}

func (c *Client) VerifyCallback(body []byte) (Callback, error) {
	if !c.configured() {
		return Callback{}, gateway.ErrPaymentProvider
	}
	form, err := url.ParseQuery(string(body))
	if err != nil || form.Get("merchantCode") != c.merchantCode {
		return Callback{}, gateway.ErrInvalidPaymentNotification
	}
	for _, values := range form {
		if len(values) != 1 {
			return Callback{}, gateway.ErrInvalidPaymentNotification
		}
	}
	cb := Callback{
		OrderID: form.Get("merchantOrderId"), Reference: form.Get("reference"), PaymentCode: form.Get("paymentCode"),
		ResultCode: form.Get("resultCode"), PublisherOrderID: form.Get("publisherOrderId"),
	}
	// Duitku signs the original amount string, including any leading zeroes.
	raw := form.Get("amount")
	want := c.signature(raw + cb.OrderID + cb.Reference + cb.PaymentCode + cb.ResultCode + cb.PublisherOrderID)
	if !hmac.Equal([]byte(want), []byte(form.Get("signature"))) {
		return Callback{}, gateway.ErrInvalidPaymentNotification
	}
	amount, err := strconv.ParseUint(raw, 10, 63)
	if err != nil || amount == 0 || !gateway.ValidOrderRef(cb.OrderID) || len(cb.OrderID) > 50 ||
		!gateway.ValidOrderRef(cb.Reference) || cb.PaymentCode == "" || cb.PublisherOrderID == "" ||
		(cb.ResultCode != "00" && cb.ResultCode != "01" && cb.ResultCode != "02") {
		return Callback{}, gateway.ErrInvalidPaymentNotification
	}
	cb.Amount = int64(amount)
	return cb, nil
}
