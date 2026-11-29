package httpdelivery

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/domain/money"
	"github.com/2inxs/openbanking-service/internal/usecase/analytics"
)

const maxAnalyticsAccountIDs = 50

type AnalyticsSummaryResponse struct {
	Currency               string `json:"currency"`
	TotalBalance           string `json:"total_balance"`
	TotalIncome            string `json:"total_income"`
	TotalExpense           string `json:"total_expense"`
	NetFlow                string `json:"net_flow"`
	AccountsIncluded       int    `json:"accounts_included"`
	AccountsWithoutBalance int    `json:"accounts_without_balance"`
}
type AnalyticsHandler struct {
	uc          *analytics.Service
	currentUser func(*http.Request) domain.UserID
}

func NewAnalyticsHandler(uc *analytics.Service, currentUser func(*http.Request) domain.UserID) *AnalyticsHandler {
	return &AnalyticsHandler{uc: uc, currentUser: currentUser}
}
func (h *AnalyticsHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/analytics/summary", h.Summary)
}
func (h *AnalyticsHandler) Summary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rawCurrency := strings.ToUpper(strings.TrimSpace(q.Get("currency")))
	if rawCurrency == "" {
		writeError(w, http.StatusBadRequest, "validation.currency_required", "Не указан параметр currency")
		return
	}
	rawFrom := strings.TrimSpace(q.Get("from"))
	if rawFrom == "" {
		writeError(w, http.StatusBadRequest, "validation.from_required", "Не указан параметр from")
		return
	}
	fromTime, err := time.Parse(time.RFC3339, rawFrom)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation.invalid_from", "Некорректный формат from, ожидается RFC3339")
		return
	}
	rawTo := strings.TrimSpace(q.Get("to"))
	if rawTo == "" {
		writeError(w, http.StatusBadRequest, "validation.to_required", "Не указан параметр to")
		return
	}
	toTime, err := time.Parse(time.RFC3339, rawTo)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation.invalid_to", "Некорректный формат to, ожидается RFC3339")
		return
	}
	var accountIDs []domain.AccountID
	if rawIDs := strings.TrimSpace(q.Get("account_ids")); rawIDs != "" {
		parts := strings.Split(rawIDs, ",")
		if len(parts) > maxAnalyticsAccountIDs {
			writeError(w, http.StatusBadRequest, "validation.too_many_account_ids", "Превышено максимальное количество счетов в account_ids")
			return
		}
		seen := make(map[string]struct{}, len(parts))
		for _, part := range parts {
			id := strings.TrimSpace(part)
			if !isUUID(id) {
				writeError(w, http.StatusBadRequest, "validation.invalid_account_id", "Некорректный идентификатор счёта в account_ids")
				return
			}
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				accountIDs = append(accountIDs, domain.AccountID(id))
			}
		}
	}
	res, err := h.uc.Summary(r.Context(), analytics.SummaryQuery{
		UserID:     h.currentUser(r),
		Currency:   money.Currency(rawCurrency),
		From:       fromTime,
		To:         toTime,
		AccountIDs: accountIDs,
	})
	if err != nil {
		if errors.Is(err, analytics.ErrRateNotFound) {
			writeError(w, http.StatusUnprocessableEntity, "currency.rate_not_found", "Отсутствует курс валюты на требуемую дату для конвертации")
			return
		}
		writeUsecaseError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, AnalyticsSummaryResponse{
		Currency:               string(res.Currency),
		TotalBalance:           res.TotalBalance.String(),
		TotalIncome:            res.TotalIncome.String(),
		TotalExpense:           res.TotalExpense.String(),
		NetFlow:                res.NetFlow.String(),
		AccountsIncluded:       res.AccountsIncluded,
		AccountsWithoutBalance: res.AccountsWithoutBalance,
	})
}
