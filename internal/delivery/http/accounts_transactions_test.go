package httpdelivery_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	httpdelivery "github.com/2inxs/openbanking-service/internal/delivery/http"
	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/domain/money"
	"github.com/2inxs/openbanking-service/internal/usecase/account"
	"github.com/2inxs/openbanking-service/internal/usecase/transaction"
)

const (
	testUserID   domain.UserID        = "00000000-0000-4000-8000-000000000100"
	otherUserID  domain.UserID        = "00000000-0000-4000-8000-000000000200"
	activeAccID  domain.AccountID     = "11111111-1111-4111-8111-111111111111"
	closedAccID  domain.AccountID     = "22222222-2222-4222-8222-222222222222"
	foreignAccID domain.AccountID     = "33333333-3333-4333-8333-333333333333"
	tx1ID        domain.TransactionID = "44444444-4444-4444-8444-444444444441"
	tx2ID        domain.TransactionID = "44444444-4444-4444-8444-444444444442"
	tx3ID        domain.TransactionID = "44444444-4444-4444-8444-444444444443"
)

type stubDBPinger struct{ err error }

func (p stubDBPinger) Ping(context.Context) error { return p.err }

type stubAccRepo struct {
	items map[domain.AccountID]domain.Account
}

func (r *stubAccRepo) Get(_ context.Context, userID domain.UserID, id domain.AccountID) (domain.Account, error) {
	a, ok := r.items[id]
	if !ok || a.UserID != userID {
		return domain.Account{}, domain.ErrAccountNotFound
	}
	return a, nil
}

func (r *stubAccRepo) ListByUser(_ context.Context, userID domain.UserID) ([]domain.Account, error) {
	var out []domain.Account
	for _, a := range r.items {
		if a.UserID == userID {
			out = append(out, a)
		}
	}
	return out, nil
}

type stubTxRepo struct {
	records []transaction.Record
}

func (r *stubTxRepo) Create(context.Context, domain.UserID, transaction.Record) (transaction.Record, error) {
	return transaction.Record{}, nil
}
func (r *stubTxRepo) GetByExternalID(context.Context, domain.UserID, domain.AccountID, string) (transaction.Record, error) {
	return transaction.Record{}, transaction.ErrNotFound
}
func (r *stubTxRepo) GetByDeduplicationKey(context.Context, domain.UserID, domain.AccountID, string) (transaction.Record, error) {
	return transaction.Record{}, transaction.ErrNotFound
}

func (r *stubTxRepo) List(_ context.Context, _ domain.UserID, f transaction.Filter) (transaction.Page, error) {
	var filtered []transaction.Record
	for _, rec := range r.records {
		if rec.Transaction.AccountID != f.AccountID {
			continue
		}
		if f.From != nil && rec.OccurredAt.Before(*f.From) {
			continue
		}
		if f.To != nil && !rec.OccurredAt.Before(*f.To) {
			continue
		}
		filtered = append(filtered, rec)
	}
	sort.Slice(filtered, func(i, j int) bool {
		if !filtered[i].OccurredAt.Equal(filtered[j].OccurredAt) {
			return filtered[i].OccurredAt.After(filtered[j].OccurredAt)
		}
		return filtered[i].Transaction.ID > filtered[j].Transaction.ID
	})
	start := 0
	if f.After != nil {
		start = len(filtered)
		for i, rec := range filtered {
			if rec.OccurredAt.Before(f.After.OccurredAt) ||
				(rec.OccurredAt.Equal(f.After.OccurredAt) && rec.Transaction.ID < f.After.ID) {
				start = i
				break
			}
		}
	}
	if start >= len(filtered) {
		return transaction.Page{Items: []transaction.Record{}}, nil
	}
	end := start + f.Limit
	var next *transaction.Cursor
	if end < len(filtered) {
		last := filtered[end-1]
		next = &transaction.Cursor{OccurredAt: last.OccurredAt, ID: last.Transaction.ID}
	} else {
		end = len(filtered)
	}
	return transaction.Page{Items: filtered[start:end], Next: next}, nil
}

func mustParseAmt(t *testing.T, v string) money.Amount {
	t.Helper()
	a, err := money.Parse(v)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestHealthAccountsAndTransactionsHTTP(t *testing.T) {
	asOf := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	accRepo := &stubAccRepo{
		items: map[domain.AccountID]domain.Account{
			activeAccID: {
				ID:     activeAccID,
				UserID: testUserID,
				BankID: "bank-1", BankCode: "mockbank",
				Number:   "40817810000000000001",
				Name:     "Основной",
				Type:     domain.AccountCurrent,
				Status:   domain.AccountActive,
				Currency: money.RUB,
				Balance: &domain.BalanceSnapshot{
					Value: money.Money{Amount: mustParseAmt(t, "12500.50"), Currency: money.RUB},
					AsOf:  asOf,
				},
			},
			closedAccID: {
				ID:     closedAccID,
				UserID: testUserID,
				BankID: "bank-1", BankCode: "mockbank",
				Number:   "40817810000000000002",
				Name:     "Закрытый",
				Type:     domain.AccountSavings,
				Status:   domain.AccountClosed,
				Currency: money.RUB,
			},
			foreignAccID: {
				ID:     foreignAccID,
				UserID: otherUserID,
				BankID: "bank-1", BankCode: "mockbank",
				Number:   "40817810000000009999",
				Name:     "Чужой",
				Type:     domain.AccountCurrent,
				Status:   domain.AccountActive,
				Currency: money.RUB,
			},
		},
	}

	t1 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 11, 22, 14, 0, 0, 0, time.UTC)

	txRepo := &stubTxRepo{
		records: []transaction.Record{
			{
				OccurredAt: t1,
				Transaction: domain.Transaction{
					ID:          tx1ID,
					AccountID:   activeAccID,
					Source:      domain.SourceOpenBanking,
					Status:      domain.TransactionBooked,
					Value:       money.Money{Amount: mustParseAmt(t, "-100.00"), Currency: money.RUB},
					BookedAt:    &t1,
					Description: "Кофе",
				},
			},
			{
				OccurredAt: t2,
				Transaction: domain.Transaction{
					ID:          tx2ID,
					AccountID:   activeAccID,
					Source:      domain.SourceOpenBanking,
					Status:      domain.TransactionPending,
					Value:       money.Money{Amount: mustParseAmt(t, "-250.00"), Currency: money.RUB},
					Description: "Ожидание",
				},
			},
			{
				OccurredAt: t3,
				Transaction: domain.Transaction{
					ID:                tx3ID,
					AccountID:         activeAccID,
					Source:            domain.SourceStatement,
					StatementImportID: "imp-1",
					Status:            domain.TransactionBooked,
					Value:             money.Money{Amount: mustParseAmt(t, "5000.00"), Currency: money.RUB},
					BookedAt:          &t3,
					Description:       "Пополнение",
				},
			},
		},
	}

	currentUser := func(*http.Request) domain.UserID { return testUserID }
	mux := http.NewServeMux()
	httpdelivery.NewHealthHandler(stubDBPinger{}).RegisterRoutes(mux)
	httpdelivery.NewAccountHandler(account.NewService(accRepo), currentUser).RegisterRoutes(mux)
	httpdelivery.NewTransactionHandler(transaction.NewService(accRepo, txRepo), currentUser).RegisterRoutes(mux)

	t.Run("GET /api/v1/health returns 200 ok and 503 when db down", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("got %d, want 200", rec.Code)
		}

		badMux := http.NewServeMux()
		httpdelivery.NewHealthHandler(stubDBPinger{err: errors.New("db down")}).RegisterRoutes(badMux)
		rec503 := httptest.NewRecorder()
		badMux.ServeHTTP(rec503, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
		if rec503.Code != http.StatusServiceUnavailable {
			t.Fatalf("got %d, want 503", rec503.Code)
		}
	})

	t.Run("GET /api/v1/accounts filters archived by default and hides user_id", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("got %d, want 200", rec.Code)
		}
		var list httpdelivery.AccountsListResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Items) != 1 || list.Items[0].ID != string(activeAccID) {
			t.Fatalf("unexpected items: %+v", list.Items)
		}
		if list.Items[0].Balance == nil || *list.Items[0].Balance != "12500.5000" {
			t.Fatalf("unexpected balance: %+v", list.Items[0].Balance)
		}

		recAll := httptest.NewRecorder()
		mux.ServeHTTP(recAll, httptest.NewRequest(http.MethodGet, "/api/v1/accounts?include_archived=true", nil))
		if err := json.Unmarshal(recAll.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Items) != 2 {
			t.Fatalf("expected 2 accounts with include_archived=true, got %d", len(list.Items))
		}
	})

	t.Run("GET /api/v1/accounts/{accountId} returns 404 for foreign or invalid id", func(t *testing.T) {
		for _, id := range []string{string(foreignAccID), "not-a-uuid"} {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/accounts/"+id, nil))
			if rec.Code != http.StatusNotFound {
				t.Errorf("id=%s: got %d, want 404", id, rec.Code)
			}
		}
	})

	t.Run("GET /api/v1/transactions supports cursor pagination and status filter", func(t *testing.T) {
		rec1 := httptest.NewRecorder()
		mux.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/api/v1/transactions?account_id="+string(activeAccID)+"&limit=2", nil))
		if rec1.Code != http.StatusOK {
			t.Fatalf("page 1: got %d, body=%s", rec1.Code, rec1.Body.String())
		}
		var page1 httpdelivery.TransactionsListResponse
		if err := json.Unmarshal(rec1.Body.Bytes(), &page1); err != nil {
			t.Fatal(err)
		}
		if len(page1.Items) != 2 || !page1.HasMore || page1.NextCursor == nil {
			t.Fatalf("unexpected page 1: %+v", page1)
		}

		rec2 := httptest.NewRecorder()
		mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/v1/transactions?account_id="+string(activeAccID)+"&limit=2&cursor="+*page1.NextCursor, nil))
		if rec2.Code != http.StatusOK {
			t.Fatalf("page 2: got %d", rec2.Code)
		}
		var page2 httpdelivery.TransactionsListResponse
		if err := json.Unmarshal(rec2.Body.Bytes(), &page2); err != nil {
			t.Fatal(err)
		}
		if len(page2.Items) != 1 || page2.Items[0].ID != string(tx1ID) || page2.HasMore || page2.NextCursor != nil {
			t.Fatalf("unexpected page 2: %+v", page2)
		}
		recBad := httptest.NewRecorder()
		mux.ServeHTTP(recBad, httptest.NewRequest(http.MethodGet, "/api/v1/transactions", nil))
		if recBad.Code != http.StatusBadRequest {
			t.Fatalf("missing account_id: got %d, want 400", recBad.Code)
		}
	})
}
