package duitku

import (
	"github.com/laravel-paas/backend/internal/services/billing/gateway"
	"github.com/laravel-paas/shared/models"
)

// Duitku uses 01 for a failed callback but a pending status inquiry.
func (event Callback) TopupStatus() (models.TopupStatus, error) {
	switch event.ResultCode {
	case "00":
		return models.TopupStatusPaid, nil
	case "01", "02":
		return models.TopupStatusFailed, nil
	default:
		return "", gateway.ErrInvalidPaymentNotification
	}
}

func (result Status) TopupStatus() (models.TopupStatus, error) {
	switch result.StatusCode {
	case "00":
		return models.TopupStatusPaid, nil
	case "01":
		return models.TopupStatusPending, nil
	case "02":
		return models.TopupStatusFailed, nil
	default:
		return "", gateway.ErrInvalidPaymentNotification
	}
}
