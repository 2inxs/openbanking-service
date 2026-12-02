package httpdelivery_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	httpdelivery "github.com/2inxs/openbanking-service/internal/delivery/http"
	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/domain/money"
	"github.com/2inxs/openbanking-service/internal/usecase/banksync"
	"github.com/2inxs/openbanking-service/internal/usecase/transaction"
)

var syncNow = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

type syncConnStub struct {
	conn     domain.BankConnection
	conflict bool
	gets     int
}

func (s *syncConnStub) Get(_ context.Context, user domain.UserID, id domain.BankConnectionID) (domain.BankConnection, error) {
	s.gets++
	if s.conn.ID != id || s.conn.UserID != user {
		return domain.BankConnection{}, banksync.ErrConnectionNotFound
	}
	return s.conn, nil
}

func (s *syncConnStub) UpdateSyncState(_ context.Context, _ domain.UserID, _ domain.BankConnectionID, version int64, st banksync.ConnectionSyncState) (domain.BankConnection, error) {
	if s.conflict || version != s.conn.Version {
		return domain.BankConnection{}, banksync.ErrConnectionConflict
	}
	s.conn.Status, s.conn.LastSyncError = st.Status, st.LastSyncError
	if st.LastSyncedAt != nil {
		s.conn.LastSyncedAt = st.LastSyncedAt
	}
	s.conn.Version++
	return s.conn, nil
}

func (s *syncConnStub) Create(context.Context, domain.BankConnection) (domain.BankConnection, error) {
	panic("not used")
}

func (s *syncConnStub) GetByBank(context.Context, domain.UserID, domain.BankID) (domain.BankConnection, error) {
	panic("not used")
}

type syncAccountsStub struct{ saved []domain.Account }

func (s *syncAccountsStub) UpsertExternal(_ context.Context, a domain.Account) (domain.Account, error) {
	s.saved = append(s.saved, a)
	return a, nil
}

func (s *syncAccountsStub) ListByUser(context.Context, domain.UserID) ([]domain.Account, error) {
	return nil, nil
}

func (s *syncAccountsStub) Create(context.Context, domain.Account) (domain.Account, error) {
	panic("not used")
}

func (s *syncAccountsStub) BindExternal(context.Context, domain.UserID, domain.AccountID, domain.BankConnectionID, string) (domain.Account, error) {
	panic("not used")
}

func (s *syncAccountsStub) UpdateBalance(context.Context, domain.UserID, domain.AccountID, domain.BalanceSnapshot) error {
	panic("not used")
}

type syncTxStub struct{ saved []transaction.Record }

func (s *syncTxStub) UpdateFromBank(context.Context, domain.UserID, transaction.Record) (transaction.Record, error) {
	panic("not used")
}

func (s *syncTxStub) PendingBatch(context.Context, domain.UserID, domain.BankConnectionID, time.Time, int64, int) (banksync.PendingBatch, error) {
	return banksync.PendingBatch{}, nil
}

func (s *syncTxStub) Create(_ context.Context, _ domain.UserID, r transaction.Record) (transaction.Record, error) {
	s.saved = append(s.saved, r)
	return r, nil
}

func (s *syncTxStub) GetByDeduplicationKey(context.Context, domain.UserID, domain.AccountID, string) (transaction.Record, error) {
	return transaction.Record{}, transaction.ErrNotFound
}

func (s *syncTxStub) GetByExternalID(context.Context, domain.UserID, domain.AccountID, string) (transaction.Record, error) {
	panic("not used")
}

func (s *syncTxStub) List(context.Context, domain.UserID, transaction.Filter) (transaction.Page, error) {
	panic("not used")
}

type syncRunnerStub struct {
	conns    *syncConnStub
	accounts *syncAccountsStub
	txs      *syncTxStub
}

func (r syncRunnerStub) Within(_ context.Context, fn func(banksync.Repositories) error) error {
	return fn(banksync.Repositories{Accounts: r.accounts, Connections: r.conns, Transactions: r.txs})
}

type syncBankStub struct{ err error }

func (b syncBankStub) Accounts(context.Context) ([]banksync.BankAccount, error) {
	if b.err != nil {
		return nil, b.err
	}
	return []banksync.BankAccount{{ExternalID: "ext-1", Number: "40817810000000000001", Name: "Текущий",
		Type: domain.AccountCurrent, Status: domain.AccountActive, Currency: "RUB"}}, nil
}

func (b syncBankStub) Balance(context.Context, string) (domain.BalanceSnapshot, error) {
	return domain.BalanceSnapshot{Value: syncRub("1500.00"), AsOf: syncNow}, nil
}

func (b syncBankStub) Transactions(context.Context, string, time.Time, time.Time) ([]banksync.BankTransaction, error) {
	booked := syncNow.Add(-time.Hour)
	return []banksync.BankTransaction{{ExternalID: "tx-1", Status: domain.TransactionBooked, RawStatus: "Booked",
		Value: syncRub("-300.00"), BookedAt: &booked}}, nil
}

func syncRub(v string) money.Money {
	a, err := money.Parse(v)
	if err != nil {
		panic(err)
	}
	return money.Money{Amount: a, Currency: "RUB"}
}

type seqIDStub struct{ n int }

func (g *seqIDStub) NewID() (string, error) {
	g.n++
	return fmt.Sprintf("id-%d", g.n), nil
}

func newSyncMux(conns *syncConnStub, bank syncBankStub) *http.ServeMux {
	runner := syncRunnerStub{conns: conns, accounts: &syncAccountsStub{}, txs: &syncTxStub{}}
	svc := banksync.NewService(banksStub{}, conns, map[domain.BankCode]banksync.BankClient{"mockbank": bank}, &seqIDStub{}).
		WithSync(runner, func() time.Time { return syncNow }).WithPendingReader(runner.txs)
	mux := http.NewServeMux()
	httpdelivery.NewBankSyncHandler(svc, func(*http.Request) domain.UserID { return demoUser }).RegisterRoutes(mux)
	return mux
}

func activeConn() *syncConnStub {
	return &syncConnStub{conn: domain.BankConnection{ID: ownConnID, UserID: demoUser, BankID: mockID,
		BankCode: "mockbank", Status: domain.ConnectionActive, Version: 1}}
}

func TestSyncConnectionHTTP(t *testing.T) {
	mux := newSyncMux(activeConn(), syncBankStub{})

	rec := serve(mux, http.MethodPost, "/api/v1/bank-connections/"+ownConnID+"/sync", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	var got httpdelivery.SyncReportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := httpdelivery.SyncReportResponse{ConnectionID: ownConnID, AccountsSynced: 1,
		TransactionsImported: 1, TransactionsSkipped: 0, SyncedAt: syncNow}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("report = %+v, want %+v", got, want)
	}
}

func TestSyncConnectionHTTPErrors(t *testing.T) {
	tests := []struct {
		name  string
		id    string
		setup func(*syncConnStub)
		bank  syncBankStub
		want  int
		code  string
	}{
		{"foreign or missing connection", missingConnID, nil, syncBankStub{}, http.StatusNotFound, "connection.not_found"},
		{"disconnected", ownConnID, func(c *syncConnStub) { c.conn.Status = domain.ConnectionDisconnected },
			syncBankStub{}, http.StatusConflict, "connection.not_syncable"},
		{"sync in progress", ownConnID, func(c *syncConnStub) { c.conflict = true },
			syncBankStub{}, http.StatusConflict, "connection.sync_in_progress"},
		{"bank rejected token", ownConnID, nil,
			syncBankStub{err: fmt.Errorf("openbanking: token dev_token_123: %w", banksync.ErrBankUnauthorized)},
			http.StatusBadGateway, "bank.unavailable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conns := activeConn()
			if tt.setup != nil {
				tt.setup(conns)
			}
			rec := serve(newSyncMux(conns, tt.bank), http.MethodPost, "/api/v1/bank-connections/"+tt.id+"/sync", "")

			var body httpdelivery.ErrorResponse
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			if rec.Code != tt.want || body.Code != tt.code {
				t.Fatalf("status %d code %q, want %d %q", rec.Code, body.Code, tt.want, tt.code)
			}
			if strings.Contains(rec.Body.String(), "dev_token_123") {
				t.Fatalf("token leaked into response: %s", rec.Body)
			}
		})
	}
}

func TestSyncConnectionHTTPRejectsInvalidID(t *testing.T) {
	conns := activeConn()
	rec := serve(newSyncMux(conns, syncBankStub{}), http.MethodPost, "/api/v1/bank-connections/not-a-uuid/sync", "")
	if rec.Code != http.StatusNotFound || conns.gets != 0 {
		t.Fatalf("status %d, repository calls %d; want 404 and 0", rec.Code, conns.gets)
	}
}
