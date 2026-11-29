package httpdelivery

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/usecase/currency"
)

type ErrorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, ErrorResponse{Code: code, Message: message})
}

func writeUsecaseError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, msg := resolveError(err)
	if status >= http.StatusInternalServerError {
		slog.ErrorContext(r.Context(), "request failed",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.String("error", err.Error()),
		)
	}
	writeError(w, status, code, msg)
}

func resolveError(err error) (int, string, string) {
	switch {
	case errors.Is(err, domain.ErrAccountNotFound):
		return http.StatusNotFound, "account.not_found", "Счёт не найден"
	case errors.Is(err, domain.ErrInvalidModel):
		return http.StatusBadRequest, "validation.invalid_input", "Некорректные параметры запроса"
	case errors.Is(err, currency.ErrInvalidCurrency):
		return http.StatusBadRequest, "currency.invalid_code", "Некорректный код валюты"
	case errors.Is(err, currency.ErrRateNotFound):
		return http.StatusNotFound, "currency.rate_not_found", "Курс для указанной валюты не найден"
	default:
		return http.StatusInternalServerError, "internal.error", "Внутренняя ошибка сервера"
	}
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return false
			}
		}
	}
	return true
}
