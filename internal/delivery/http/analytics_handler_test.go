package httpdelivery_test

import (
	"context"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	httpdelivery "github.com/2inxs/openbanking-service/internal/delivery/http"
	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/domain/money"
	"github.com/2inxs/openbanking-service/internal/usecase/analytics"
	"github.com/2inxs/openbanking-service/internal/usecase/currency"
	"github.com/2inxs/openbanking-service/internal/usecase/transaction"
)

type analyticsAccStub struct {
	items []domain.Account
}

func (s *analyticsAccStub) ListByUser(_ context.Context, userID domain.UserID) ([]domain.Account, error) {
	var out []domain.Account
	for _, a := range s.items {
		if a.UserID == userID {
			out = append(out, a)
		}
	}
	return out, nil
}

type analyticsTxStub struct{}

func (s *analyticsTxStub) List(context.Context, domain.UserID, transaction.Filter) (transaction.Page, error) {
	return transaction.Page{Items: []transaction.Record{}}, nil
}

type analyticsRateStub struct {
	rates map[money.Currency]domain.ExchangeRate
}

func (r *analyticsRateStub) GetRate(_ context.Context, cur money.Currency, _ *time.Time) (domain.ExchangeRate, error) {
	v, ok := r.rates[cur]
	if !ok {
		return domain.ExchangeRate{}, currency.ErrRateNotFound
	}
	return v, nil
}
func (r *analyticsRateStub) SaveBatch(context.Context, domain.DailyRates) error { return nil }
func TestAnalyticsSummaryHTTP(t *testing.T) {
	userID := domain.UserID("00000000-0000-4000-8000-000000000100")
	accID := domain.AccountID("11111111-1111-4111-8111-111111111111")
	d := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	amt, err := money.Parse("100.00")
	if err != nil {
		t.Fatal(err)
	}
	accRepo := &analyticsAccStub{
		items: []domain.Account{
			{
				ID:       accID,
				UserID:   userID,
				BankID:   "bank-1",
				BankCode: "mockbank",
				Number:   "40817810000000000001",
				Name:     "Основной",
				Type:     domain.AccountCurrent,
				Status:   domain.AccountActive,
				Currency: "USD",
				Balance: &domain.BalanceSnapshot{
					Value: money.Money{Amount: amt, Currency: "USD"},
					AsOf:  d,
				},
			},
		},
	}
	rateRepo := &analyticsRateStub{
		rates: map[money.Currency]domain.ExchangeRate{
			"USD": {Currency: "USD", RateDate: d, RUBPerUnit: big.NewRat(90, 1)},
		},
	}
	svc := analytics.NewService(accRepo, &analyticsTxStub{}, currency.NewService(nil, rateRepo))
	mux := http.NewServeMux()
	httpdelivery.NewAnalyticsHandler(svc, func(*http.Request) domain.UserID { return userID }).RegisterRoutes(mux)
	// 1. Успешный расчёт в RUB -> 200 OK
	req := httptest.NewRequest(http.MethodGet, "/api/v1/analytics/summary?currency=RUB&from=2026-11-01T00:00:00Z&to=2026-11-30T00:00:00Z", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var resp httpdelivery.AnalyticsSummaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.TotalBalance != "9000.0000" || resp.AccountsIncluded != 1 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	// 2. Отсутствие курса -> 422 Unprocessable Entity
	req422 := httptest.NewRequest(http.MethodGet, "/api/v1/analytics/summary?currency=EUR&from=2026-11-01T00:00:00Z&to=2026-11-30T00:00:00Z", nil)
	rec422 := httptest.NewRecorder()
	mux.ServeHTTP(rec422, req422)
	if rec422.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got %d, want 422", rec422.Code)
	}
	// 3. Некорректные параметры -> 400 Bad Request
	req400 := httptest.NewRequest(http.MethodGet, "/api/v1/analytics/summary?currency=RUB&from=2026-11-30T00:00:00Z&to=2026-11-01T00:00:00Z", nil)
	rec400 := httptest.NewRecorder()
	mux.ServeHTTP(rec400, req400)
	if rec400.Code != http.StatusBadRequest {
		t.Fatalf("got %d, want 400", rec400.Code)
	}
}
