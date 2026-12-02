package analytics_test

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/domain/money"
	"github.com/2inxs/openbanking-service/internal/usecase/analytics"
	"github.com/2inxs/openbanking-service/internal/usecase/currency"
	"github.com/2inxs/openbanking-service/internal/usecase/transaction"
)

type stubAccounts struct {
	items []domain.Account
}

func (s *stubAccounts) ListByUser(_ context.Context, userID domain.UserID) ([]domain.Account, error) {
	var out []domain.Account
	for _, a := range s.items {
		if a.UserID == userID {
			out = append(out, a)
		}
	}
	return out, nil
}

type stubTxReader struct {
	records []transaction.Record
}

func (s *stubTxReader) ListBooked(_ context.Context, _ domain.UserID, f transaction.Filter) (transaction.Page, error) {
	var filtered []transaction.Record
	for _, r := range s.records {
		if r.Transaction.AccountID != f.AccountID {
			continue
		}
		if r.Transaction.Status != domain.TransactionBooked || r.Transaction.BookedAt == nil {
			continue
		}
		if f.From != nil && r.Transaction.BookedAt.Before(*f.From) {
			continue
		}
		if f.To != nil && !r.Transaction.BookedAt.Before(*f.To) {
			continue
		}
		filtered = append(filtered, r)
	}
	return transaction.Page{Items: filtered}, nil
}

type stubRateRepo struct {
	latest     map[money.Currency]domain.ExchangeRate
	historical map[string]domain.ExchangeRate
}

func (r *stubRateRepo) GetRate(_ context.Context, cur money.Currency, date *time.Time) (domain.ExchangeRate, error) {
	if date != nil {
		key := string(cur) + "|" + date.UTC().Format("2006-01-02")
		if rate, ok := r.historical[key]; ok {
			return rate, nil
		}
		if date.UTC().Format("2006-01-02") == "2026-11-10" || date.UTC().Format("2006-01-02") == "2026-11-15" {
			return domain.ExchangeRate{}, currency.ErrRateNotFound
		}
	}
	rate, ok := r.latest[cur]
	if !ok {
		return domain.ExchangeRate{}, currency.ErrRateNotFound
	}
	return rate, nil
}

func (r *stubRateRepo) SaveBatch(context.Context, domain.DailyRates) error { return nil }

func mustAmt(t *testing.T, v string) money.Amount {
	t.Helper()
	a, err := money.Parse(v)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAnalyticsSummary_MultiCurrencyHistoricalRatesAndIsolation(t *testing.T) {
	ctx := context.Background()
	u1 := domain.UserID("user-1")
	u2 := domain.UserID("user-2")

	dTx1 := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	dTx2 := time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC)
	dLatest := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)

	rateRepo := &stubRateRepo{
		latest: map[money.Currency]domain.ExchangeRate{
			"USD": {Currency: "USD", RateDate: dLatest, RUBPerUnit: big.NewRat(100, 1)},
		},
		historical: map[string]domain.ExchangeRate{
			"USD|2026-11-10": {Currency: "USD", RateDate: dTx1, RUBPerUnit: big.NewRat(90, 1)},
			"USD|2026-11-15": {Currency: "USD", RateDate: dTx2, RUBPerUnit: big.NewRat(95, 1)},
		},
	}
	convSvc := currency.NewService(nil, rateRepo)

	accRUB := domain.AccountID("acc-rub")
	accUSD := domain.AccountID("acc-usd")
	accNoBal := domain.AccountID("acc-nobal")
	accForeign := domain.AccountID("acc-foreign")

	accReader := &stubAccounts{
		items: []domain.Account{
			{
				ID:       accRUB,
				UserID:   u1,
				BankID:   "bank-1",
				Number:   "40817810000000000001",
				Name:     "Рублёвый",
				Type:     domain.AccountCurrent,
				Status:   domain.AccountActive,
				Currency: money.RUB,
				Balance: &domain.BalanceSnapshot{
					Value: money.Money{Amount: mustAmt(t, "50000.00"), Currency: money.RUB},
					AsOf:  dLatest,
				},
			},
			{
				ID:       accUSD,
				UserID:   u1,
				BankID:   "bank-1",
				Number:   "40817840000000000002",
				Name:     "Долларовый",
				Type:     domain.AccountCurrent,
				Status:   domain.AccountActive,
				Currency: "USD",
				Balance: &domain.BalanceSnapshot{
					Value: money.Money{Amount: mustAmt(t, "200.00"), Currency: "USD"},
					AsOf:  dLatest,
				},
			},
			{
				ID:       accNoBal,
				UserID:   u1,
				BankID:   "bank-1",
				Number:   "40817810000000000003",
				Name:     "Из выписки без остатка",
				Type:     domain.AccountSavings,
				Status:   domain.AccountClosed,
				Currency: money.RUB,
				Balance:  nil,
			},
			{
				ID:       accForeign,
				UserID:   u2,
				BankID:   "bank-1",
				Number:   "40817810000000009999",
				Name:     "Чужой",
				Type:     domain.AccountCurrent,
				Status:   domain.AccountActive,
				Currency: money.RUB,
				Balance: &domain.BalanceSnapshot{
					Value: money.Money{Amount: mustAmt(t, "999999.00"), Currency: money.RUB},
					AsOf:  dLatest,
				},
			},
		},
	}

	b1 := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	b2 := time.Date(2026, 11, 15, 14, 0, 0, 0, time.UTC)

	txReader := &stubTxReader{
		records: []transaction.Record{
			{
				OccurredAt: b1,
				Transaction: domain.Transaction{
					ID:          "tx-1",
					AccountID:   accUSD,
					Source:      domain.SourceOpenBanking,
					Status:      domain.TransactionBooked,
					Value:       money.Money{Amount: mustAmt(t, "100.00"), Currency: "USD"},
					BookedAt:    &b1,
					Description: "Доход в USD",
				},
			},
			{
				OccurredAt: b2,
				Transaction: domain.Transaction{
					ID:          "tx-2",
					AccountID:   accUSD,
					Source:      domain.SourceOpenBanking,
					Status:      domain.TransactionBooked,
					Value:       money.Money{Amount: mustAmt(t, "-20.00"), Currency: "USD"},
					BookedAt:    &b2,
					Description: "Расход в USD",
				},
			},
			{
				OccurredAt: b2,
				Transaction: domain.Transaction{
					ID:          "tx-3",
					AccountID:   accRUB,
					Source:      domain.SourceOpenBanking,
					Status:      domain.TransactionBooked,
					Value:       money.Money{Amount: mustAmt(t, "5000.00"), Currency: money.RUB},
					BookedAt:    &b2,
					Description: "Перевод между своими счетами",
				},
			},
			{
				OccurredAt: b2,
				Transaction: domain.Transaction{
					ID:          "tx-pending",
					AccountID:   accRUB,
					Source:      domain.SourceOpenBanking,
					Status:      domain.TransactionPending,
					Value:       money.Money{Amount: mustAmt(t, "-7777.00"), Currency: money.RUB},
					Description: "В обработке",
				},
			},
		},
	}

	svc := analytics.NewService(accReader, txReader, convSvc)

	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

	res, err := svc.Summary(ctx, analytics.SummaryQuery{
		UserID:   u1,
		Currency: money.RUB,
		From:     from,
		To:       to,
	})
	if err != nil {
		t.Fatalf("Summary failed: %v", err)
	}

	if res.TotalBalance.String() != "70000.0000" {
		t.Errorf("TotalBalance: got %s, want 70000.0000", res.TotalBalance.String())
	}
	if res.TotalIncome.String() != "14000.0000" {
		t.Errorf("TotalIncome: got %s, want 14000.0000", res.TotalIncome.String())
	}
	if res.TotalExpense.String() != "-1900.0000" {
		t.Errorf("TotalExpense: got %s, want -1900.0000", res.TotalExpense.String())
	}
	if res.NetFlow.String() != "12100.0000" {
		t.Errorf("NetFlow: got %s, want 12100.0000", res.NetFlow.String())
	}
	if res.AccountsIncluded != 3 || res.AccountsWithoutBalance != 1 {
		t.Errorf("Accounts counts: included=%d withoutBalance=%d", res.AccountsIncluded, res.AccountsWithoutBalance)
	}
	if len(res.AccountBalances) != 2 || len(res.RateDates) == 0 {
		t.Errorf("expected balance and rate dates metadata, got balances=%d rateDates=%d", len(res.AccountBalances), len(res.RateDates))
	}

	// Пустой период
	emptyRes, err := svc.Summary(ctx, analytics.SummaryQuery{
		UserID:   u1,
		Currency: money.RUB,
		From:     time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		To:       time.Date(2025, 2, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil || emptyRes.TotalBalance.String() != "70000.0000" || emptyRes.TotalIncome.Sign() != 0 || emptyRes.TotalExpense.Sign() != 0 {
		t.Errorf("unexpected empty period result: err=%v res=%+v", err, emptyRes)
	}

	// Чужой счёт в фильтре -> ErrInvalidInput
	if _, err := svc.Summary(ctx, analytics.SummaryQuery{
		UserID:     u1,
		Currency:   money.RUB,
		From:       from,
		To:         to,
		AccountIDs: []domain.AccountID{accForeign},
	}); !errors.Is(err, analytics.ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for foreign account, got %v", err)
	}

	// Отсутствие курса -> ErrRateNotFound
	delete(rateRepo.historical, "USD|2026-11-10")
	if _, err := svc.Summary(ctx, analytics.SummaryQuery{
		UserID:   u1,
		Currency: money.RUB,
		From:     from,
		To:       to,
	}); !errors.Is(err, analytics.ErrRateNotFound) {
		t.Errorf("expected ErrRateNotFound when historical rate missing, got %v", err)
	}
}

func TestAnalyticsSummary_MoscowMidnightCacheBoundary(t *testing.T) {
	ctx := context.Background()
	u := domain.UserID("user-msk")
	accID := domain.AccountID("acc-usd")

	nov10 := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	nov11 := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)

	rateRepo := &stubRateRepo{
		latest: map[money.Currency]domain.ExchangeRate{
			"USD": {Currency: "USD", RateDate: nov11, RUBPerUnit: big.NewRat(100, 1)},
		},
		historical: map[string]domain.ExchangeRate{
			"USD|2026-11-10": {Currency: "USD", RateDate: nov10, RUBPerUnit: big.NewRat(90, 1)},
			"USD|2026-11-11": {Currency: "USD", RateDate: nov11, RUBPerUnit: big.NewRat(100, 1)},
		},
	}

	accReader := &stubAccounts{
		items: []domain.Account{
			{
				ID:       accID,
				UserID:   u,
				BankID:   "bank-1",
				Number:   "40817840000000000001",
				Name:     "USD",
				Type:     domain.AccountCurrent,
				Status:   domain.AccountActive,
				Currency: "USD",
			},
		},
	}

	// Оба времени — один и тот же день UTC (2026-11-10), но разные дни в Europe/Moscow:
	// 12:00Z = 15:00 MSK (10 ноября, курс 90)
	// 22:00Z = 01:00 MSK (11 ноября, курс 100)
	txBeforeMidnight := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	txAfterMidnight := time.Date(2026, 11, 10, 22, 0, 0, 0, time.UTC)

	// Передаём операции от новых к старым (как возвращает репозиторий), чтобы воспроизвести баг с перезаписью кеша.
	txReader := &stubTxReader{
		records: []transaction.Record{
			{
				OccurredAt: txAfterMidnight,
				Transaction: domain.Transaction{
					ID:        "tx-after-msk",
					AccountID: accID,
					Source:    domain.SourceOpenBanking,
					Status:    domain.TransactionBooked,
					Value:     money.Money{Amount: mustAmt(t, "100.00"), Currency: "USD"},
					BookedAt:  &txAfterMidnight,
				},
			},
			{
				OccurredAt: txBeforeMidnight,
				Transaction: domain.Transaction{
					ID:        "tx-before-msk",
					AccountID: accID,
					Source:    domain.SourceOpenBanking,
					Status:    domain.TransactionBooked,
					Value:     money.Money{Amount: mustAmt(t, "100.00"), Currency: "USD"},
					BookedAt:  &txBeforeMidnight,
				},
			},
		},
	}

	svc := analytics.NewService(accReader, txReader, currency.NewService(nil, rateRepo))
	res, err := svc.Summary(ctx, analytics.SummaryQuery{
		UserID:   u,
		Currency: money.RUB,
		From:     time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC),
		To:       time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("Summary failed: %v", err)
	}
	if res.TotalIncome.String() != "19000.0000" {
		t.Fatalf("TotalIncome: got %s, want 19000.0000 (9000 + 10000)", res.TotalIncome.String())
	}
}

func TestAnalyticsSummary_ExcludesArchivedUnlessExplicitlyRequested(t *testing.T) {
	ctx := context.Background()
	u := domain.UserID("user-arch")
	activeID := domain.AccountID("acc-active")
	archID := domain.AccountID("acc-archived")
	asOf := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

	accReader := &stubAccounts{
		items: []domain.Account{
			{
				ID:       activeID,
				UserID:   u,
				BankID:   "bank-1",
				Number:   "40817810000000000001",
				Name:     "Активный",
				Type:     domain.AccountCurrent,
				Status:   domain.AccountActive,
				Currency: money.RUB,
				Balance:  &domain.BalanceSnapshot{Value: money.Money{Amount: mustAmt(t, "1000.00"), Currency: money.RUB}, AsOf: asOf},
			},
			{
				ID:         archID,
				UserID:     u,
				BankID:     "bank-1",
				Number:     "40817810000000000002",
				Name:       "Архивный",
				Type:       domain.AccountSavings,
				Status:     domain.AccountActive,
				IsArchived: true,
				Currency:   money.RUB,
				Balance:    &domain.BalanceSnapshot{Value: money.Money{Amount: mustAmt(t, "5000.00"), Currency: money.RUB}, AsOf: asOf},
			},
		},
	}

	svc := analytics.NewService(accReader, &stubTxReader{}, currency.NewService(nil, &stubRateRepo{}))
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)

	resDefault, err := svc.Summary(ctx, analytics.SummaryQuery{UserID: u, Currency: money.RUB, From: from, To: to})
	if err != nil {
		t.Fatalf("default Summary failed: %v", err)
	}
	if resDefault.AccountsIncluded != 1 || resDefault.TotalBalance.String() != "1000.0000" {
		t.Fatalf("expected only active account (1000.0000), got count=%d balance=%s", resDefault.AccountsIncluded, resDefault.TotalBalance.String())
	}

	resExplicit, err := svc.Summary(ctx, analytics.SummaryQuery{UserID: u, Currency: money.RUB, From: from, To: to, AccountIDs: []domain.AccountID{activeID, archID}})
	if err != nil {
		t.Fatalf("explicit Summary failed: %v", err)
	}
	if resExplicit.AccountsIncluded != 2 || resExplicit.TotalBalance.String() != "6000.0000" {
		t.Fatalf("expected both accounts (6000.0000), got count=%d balance=%s", resExplicit.AccountsIncluded, resExplicit.TotalBalance.String())
	}
}
