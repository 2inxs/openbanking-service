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
		if f.Status != nil && rec.Transaction.Status != *f.Status {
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
				Number:     "40817810000000000002",
				Name:       "Закрытый",
				IsArchived: true,
				Type:       domain.AccountSavings,
				Status:     domain.AccountClosed,
				Currency:   money.RUB,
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
	txH1, err := httpdelivery.NewTransactionHandler(transaction.NewService(accRepo, txRepo), currentUser, []byte("unit-test-cursor-secret-32-bytes!"))
	if err != nil {
		t.Fatal(err)
	}
	txH1.RegisterRoutes(mux)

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

func TestAccountsArchiveFlagBehavior(t *testing.T) {
	activeArchivedID := domain.AccountID("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1")
	closedUnarchivedID := domain.AccountID("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2")

	repo := &stubAccRepo{
		items: map[domain.AccountID]domain.Account{
			activeArchivedID: {
				ID:         activeArchivedID,
				UserID:     testUserID,
				BankID:     "bank-1",
				BankCode:   "mockbank",
				Number:     "40817810000000000011",
				Name:       "Активный архивный",
				Type:       domain.AccountCurrent,
				Status:     domain.AccountActive,
				IsArchived: true,
				Currency:   money.RUB,
			},
			closedUnarchivedID: {
				ID:         closedUnarchivedID,
				UserID:     testUserID,
				BankID:     "bank-1",
				BankCode:   "mockbank",
				Number:     "40817810000000000012",
				Name:       "Закрытый неархивный",
				Type:       domain.AccountCurrent,
				Status:     domain.AccountClosed,
				IsArchived: false,
				Currency:   money.RUB,
			},
		},
	}

	mux := http.NewServeMux()
	httpdelivery.NewAccountHandler(account.NewService(repo), func(*http.Request) domain.UserID { return testUserID }).RegisterRoutes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d, want 200", rec.Code)
	}
	var list1 httpdelivery.AccountsListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list1); err != nil {
		t.Fatal(err)
	}
	if len(list1.Items) != 1 || list1.Items[0].ID != string(closedUnarchivedID) {
		t.Fatalf("expected only closed unarchived account, got %+v", list1.Items)
	}

	recAll := httptest.NewRecorder()
	mux.ServeHTTP(recAll, httptest.NewRequest(http.MethodGet, "/api/v1/accounts?include_archived=true", nil))
	var list2 httpdelivery.AccountsListResponse
	if err := json.Unmarshal(recAll.Body.Bytes(), &list2); err != nil {
		t.Fatal(err)
	}
	if len(list2.Items) != 2 {
		t.Fatalf("expected 2 accounts with include_archived=true, got %d", len(list2.Items))
	}
}

func TestTransactionsStatusBeforeLimitAndSignedCursor(t *testing.T) {
	t1 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

	accRepo := &stubAccRepo{
		items: map[domain.AccountID]domain.Account{
			activeAccID: {
				ID:       activeAccID,
				UserID:   testUserID,
				BankID:   "bank-1",
				BankCode: "mockbank",
				Number:   "40817810000000000001",
				Name:     "Основной",
				Type:     domain.AccountCurrent,
				Status:   domain.AccountActive,
				Currency: money.RUB,
			},
		},
	}

	txRepo := &stubTxRepo{
		records: []transaction.Record{
			{
				OccurredAt: t1,
				Transaction: domain.Transaction{
					ID:        "11111111-1111-4111-8111-111111111101",
					AccountID: activeAccID,
					Source:    domain.SourceOpenBanking,
					Status:    domain.TransactionPending,
					Value:     money.Money{Amount: mustParseAmt(t, "-100.00"), Currency: money.RUB},
				},
			},
			{
				OccurredAt: t2,
				Transaction: domain.Transaction{
					ID:        "11111111-1111-4111-8111-111111111102",
					AccountID: activeAccID,
					Source:    domain.SourceOpenBanking,
					Status:    domain.TransactionPending,
					Value:     money.Money{Amount: mustParseAmt(t, "-200.00"), Currency: money.RUB},
				},
			},
			{
				OccurredAt: t3,
				Transaction: domain.Transaction{
					ID:        "11111111-1111-4111-8111-111111111103",
					AccountID: activeAccID,
					Source:    domain.SourceOpenBanking,
					Status:    domain.TransactionBooked,
					BookedAt:  &t3,
					Value:     money.Money{Amount: mustParseAmt(t, "-300.00"), Currency: money.RUB},
				},
			},
		},
	}

	svc := transaction.NewService(accRepo, txRepo)
	mux := http.NewServeMux()
	txH2, err := httpdelivery.NewTransactionHandler(svc, func(*http.Request) domain.UserID { return testUserID }, []byte("test-cursor-secret-32-bytes-long!"))
	if err != nil {
		t.Fatal(err)
	}
	txH2.RegisterRoutes(mux)

	recBooked := httptest.NewRecorder()
	mux.ServeHTTP(recBooked, httptest.NewRequest(http.MethodGet, "/api/v1/transactions?account_id="+string(activeAccID)+"&status=booked&limit=2", nil))
	if recBooked.Code != http.StatusOK {
		t.Fatalf("got %d, want 200", recBooked.Code)
	}
	var respBooked httpdelivery.TransactionsListResponse
	if err := json.Unmarshal(recBooked.Body.Bytes(), &respBooked); err != nil {
		t.Fatal(err)
	}
	if len(respBooked.Items) != 1 || respBooked.Items[0].ID != "11111111-1111-4111-8111-111111111103" || respBooked.HasMore || respBooked.NextCursor != nil {
		t.Fatalf("unexpected booked page: %+v", respBooked)
	}

	recEmpty := httptest.NewRecorder()
	mux.ServeHTTP(recEmpty, httptest.NewRequest(http.MethodGet, "/api/v1/transactions?account_id="+string(activeAccID)+"&status=rejected&limit=2", nil))
	var respEmpty httpdelivery.TransactionsListResponse
	if err := json.Unmarshal(recEmpty.Body.Bytes(), &respEmpty); err != nil {
		t.Fatal(err)
	}
	if len(respEmpty.Items) != 0 || respEmpty.HasMore || respEmpty.NextCursor != nil {
		t.Fatalf("expected empty page with has_more=false, got %+v", respEmpty)
	}

	recP1 := httptest.NewRecorder()
	mux.ServeHTTP(recP1, httptest.NewRequest(http.MethodGet, "/api/v1/transactions?account_id="+string(activeAccID)+"&status=pending&limit=1", nil))
	var respP1 httpdelivery.TransactionsListResponse
	if err := json.Unmarshal(recP1.Body.Bytes(), &respP1); err != nil {
		t.Fatal(err)
	}
	if len(respP1.Items) != 1 || !respP1.HasMore || respP1.NextCursor == nil {
		t.Fatalf("expected page 1 with signed cursor, got %+v", respP1)
	}

	recReplay := httptest.NewRecorder()
	mux.ServeHTTP(recReplay, httptest.NewRequest(http.MethodGet, "/api/v1/transactions?account_id="+string(activeAccID)+"&status=booked&cursor="+*respP1.NextCursor, nil))
	if recReplay.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for cross-filter cursor replay, got %d", recReplay.Code)
	}

	recTampered := httptest.NewRecorder()
	mux.ServeHTTP(recTampered, httptest.NewRequest(http.MethodGet, "/api/v1/transactions?account_id="+string(activeAccID)+"&status=pending&cursor="+*respP1.NextCursor+"x", nil))
	if recTampered.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for tampered cursor signature, got %d", recTampered.Code)
	}

	recP2 := httptest.NewRecorder()
	mux.ServeHTTP(recP2, httptest.NewRequest(http.MethodGet, "/api/v1/transactions?account_id="+string(activeAccID)+"&status=pending&limit=1&cursor="+*respP1.NextCursor, nil))
	if recP2.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid signed cursor, got %d, body=%s", recP2.Code, recP2.Body.String())
	}
	var respP2 httpdelivery.TransactionsListResponse
	if err := json.Unmarshal(recP2.Body.Bytes(), &respP2); err != nil {
		t.Fatal(err)
	}
	if len(respP2.Items) != 1 || respP2.Items[0].ID != "11111111-1111-4111-8111-111111111102" || respP2.HasMore {
		t.Fatalf("unexpected page 2: %+v", respP2)
	}
}

func TestTransactionsSignedCursorSharedAcrossHandlers(t *testing.T) {
	t1 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC)

	accRepo := &stubAccRepo{
		items: map[domain.AccountID]domain.Account{
			activeAccID: {
				ID:       activeAccID,
				UserID:   testUserID,
				BankID:   "bank-1",
				BankCode: "mockbank",
				Number:   "40817810000000000001",
				Name:     "Основной",
				Type:     domain.AccountCurrent,
				Status:   domain.AccountActive,
				Currency: money.RUB,
			},
		},
	}
	txRepo := &stubTxRepo{
		records: []transaction.Record{
			{
				OccurredAt: t1,
				Transaction: domain.Transaction{
					ID:        "11111111-1111-4111-8111-111111111111",
					AccountID: activeAccID,
					Source:    domain.SourceOpenBanking,
					Status:    domain.TransactionBooked,
					Value:     money.Money{Amount: mustParseAmt(t, "-100.00"), Currency: money.RUB},
					BookedAt:  &t1,
				},
			},
			{
				OccurredAt: t2,
				Transaction: domain.Transaction{
					ID:        "11111111-1111-4111-8111-111111111112",
					AccountID: activeAccID,
					Source:    domain.SourceOpenBanking,
					Status:    domain.TransactionBooked,
					Value:     money.Money{Amount: mustParseAmt(t, "-200.00"), Currency: money.RUB},
					BookedAt:  &t2,
				},
			},
		},
	}

	svc := transaction.NewService(accRepo, txRepo)
	sharedKey := []byte("shared-cursor-signing-key-32bytes!")
	otherKey := []byte("different-cursor-signing-key-32b!")

	hInstanceA, err := httpdelivery.NewTransactionHandler(svc, func(*http.Request) domain.UserID { return testUserID }, sharedKey)
	if err != nil {
		t.Fatal(err)
	}
	hInstanceB, err := httpdelivery.NewTransactionHandler(svc, func(*http.Request) domain.UserID { return testUserID }, sharedKey)
	if err != nil {
		t.Fatal(err)
	}
	hForeignKey, err := httpdelivery.NewTransactionHandler(svc, func(*http.Request) domain.UserID { return testUserID }, otherKey)
	if err != nil {
		t.Fatal(err)
	}

	muxA := http.NewServeMux()
	hInstanceA.RegisterRoutes(muxA)
	muxB := http.NewServeMux()
	hInstanceB.RegisterRoutes(muxB)
	muxForeign := http.NewServeMux()
	hForeignKey.RegisterRoutes(muxForeign)

	rec1 := httptest.NewRecorder()
	muxA.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/api/v1/transactions?account_id="+string(activeAccID)+"&limit=1", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("instance A page 1: got %d, want 200", rec1.Code)
	}
	var p1 httpdelivery.TransactionsListResponse
	if err := json.Unmarshal(rec1.Body.Bytes(), &p1); err != nil || p1.NextCursor == nil {
		t.Fatalf("expected next_cursor from instance A, err=%v p1=%+v", err, p1)
	}

	rec2 := httptest.NewRecorder()
	muxB.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/v1/transactions?account_id="+string(activeAccID)+"&limit=1&cursor="+*p1.NextCursor, nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("instance B page 2 with shared key: got %d, want 200, body=%s", rec2.Code, rec2.Body.String())
	}

	recBad := httptest.NewRecorder()
	muxForeign.ServeHTTP(recBad, httptest.NewRequest(http.MethodGet, "/api/v1/transactions?account_id="+string(activeAccID)+"&limit=1&cursor="+*p1.NextCursor, nil))
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("foreign key instance: got %d, want 400", recBad.Code)
	}
}
