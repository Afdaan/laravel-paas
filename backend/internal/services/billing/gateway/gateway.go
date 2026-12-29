// Package gateway defines shared validation and errors for payment providers.
package gateway

import (
	"errors"
	"strings"
)

var (
	ErrPaymentProvider            = errors.New("payment provider unavailable")
	ErrInvalidPaymentNotification = errors.New("invalid payment notification")
)

func ValidOrderRef(ref string) bool {
	if ref == "" || len(ref) > 255 || strings.TrimSpace(ref) != ref {
		return false
	}
	for i := 0; i < len(ref); i++ {
		c := ref[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			continue
		}
		return false
	}
	return true
}
