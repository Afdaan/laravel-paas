package duitku

import (
	"net/url"

	"github.com/laravel-paas/backend/internal/services/billing/gateway"
)

// Only sandbox endpoints are supported. Never accept a checkout host from a request.
const (
	ExpiryMinutes = 60
	invoicePath   = "/api/merchant/createInvoice"
	invoiceURL    = "https://api-sandbox.duitku.com" + invoicePath
	statusURL     = "https://sandbox.duitku.com/webapi/api/merchant/transactionStatus"
	checkoutHost  = "app-sandbox.duitku.com"
	checkoutPath  = "/redirect_checkout"
)

func CheckoutURL(reference string) string {
	if !gateway.ValidOrderRef(reference) {
		return ""
	}
	return "https://" + checkoutHost + checkoutPath + "?reference=" + url.QueryEscape(reference)
}

func ValidPaymentURL(raw, reference string) bool {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.Host != checkoutHost || u.User != nil ||
		u.EscapedPath() != checkoutPath || u.Fragment != "" || !gateway.ValidOrderRef(reference) {
		return false
	}
	query, err := url.ParseQuery(u.RawQuery)
	return err == nil && len(query["reference"]) == 1 && query.Get("reference") == reference
}
