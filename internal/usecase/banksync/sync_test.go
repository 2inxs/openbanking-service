package banksync

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/domain/money"
)

var syncNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

type syncStore struct {
	conn         domain.BankConnection
	accounts     map[domain.AccountID]domain.Account
	failUpsertOn string
	conflict     bool
}

func (s *syncStore) Get(_ context.Context, user domain.UserID, id domain.BankConnectionID) (domain.BankConnection, error) {
	if s.conn.ID != id || s.conn.UserID != user {
		return domain.BankConnection{}, ErrConnectionNotFound
	}
	return s.conn, nil
}

func (s *syncStore) UpdateSyncState(_ context.Context, _ domain.UserID, _ domain.BankConnectionID, version int64, st ConnectionSyncState) (domain.BankConnection, error) {
	if s.conflict || version != s.conn.Version {
		return domain.BankConnection{}, ErrConnectionConflict
	}
	s.conn.Status, s.conn.LastSyncedAt, s.conn.LastSyncError = st.Status, st.LastSyncedAt, st.LastSyncError
	s.conn.Version++
	return s.conn, nil
}

func (s *syncStore) Create(context.Context, domain.BankConnection) (domain.BankConnection, error) {
	panic("not used")
}

func (s *syncStore) GetByBank(context.Context, domain.UserID, domain.BankID) (domain.BankConnection, error) {
	panic("not used")
}

func (s *syncStore) byExternal(external string) (domain.Account, bool) {
	for _, a := range s.accounts {
		if a.ExternalAccountID == external {
			return a, true
		}
	}
	return domain.Account{}, false
}

type syncAccounts struct{ *syncStore }

func (r syncAccounts) UpsertExternal(_ context.Context, a domain.Account) (domain.Account, error) {
	if r.failUpsertOn != "" && a.ExternalAccountID == r.failUpsertOn {
		return domain.Account{}, errors.New("db is down")
	}
	if old, ok := r.byExternal(a.ExternalAccountID); ok {
		a.ID = old.ID
	}
	r.accounts[a.ID] = a
	return a, nil
}

func (r syncAccounts) BindExternal(_ context.Context, _ domain.UserID, id domain.AccountID, conn domain.BankConnectionID, external string) (domain.Account, error) {
	a := r.accounts[id]
	a.ConnectionID, a.ExternalAccountID = conn, external
	r.accounts[id] = a
	return a, nil
}

func (r syncAccounts) ListByUser(_ context.Context, user domain.UserID) ([]domain.Account, error) {
	var list []domain.Account
	for _, a := range r.accounts {
		if a.UserID == user {
			list = append(list, a)
		}
	}
	return list, nil
}

func (syncAccounts) Create(context.Context, domain.Account) (domain.Account, error) {
	panic("not used")
}

func (syncAccounts) UpdateBalance(context.Context, domain.UserID, domain.AccountID, domain.BalanceSnapshot) error {
	panic("not used")
}

type syncRunner struct{ store *syncStore }

func (r syncRunner) Within(_ context.Context, fn func(Repositories) error) error {
	saved := *r.store
	saved.accounts = make(map[domain.AccountID]domain.Account, len(r.store.accounts))
	for k, v := range r.store.accounts {
		saved.accounts[k] = v
	}
	if err := fn(Repositories{Accounts: syncAccounts{r.store}, Connections: r.store}); err != nil {
		*r.store = saved // откат
		return err
	}
	return nil
}

type syncClient struct {
	accounts     []BankAccount
	balances     map[string]domain.BalanceSnapshot
	balanceErr   error
	accountCalls int
}

func (c *syncClient) Accounts(context.Context) ([]BankAccount, error) {
	c.accountCalls++
	return c.accounts, nil
}

func (c *syncClient) Balance(_ context.Context, id string) (domain.BalanceSnapshot, error) {
	if c.balanceErr != nil {
		return domain.BalanceSnapshot{}, c.balanceErr
	}
	return c.balances[id], nil
}

func (c *syncClient) Transactions(context.Context, string, time.Time, time.Time) ([]BankTransaction, error) {
	panic("sync of accounts must not request transactions")
}

type seqIDs struct{ n int }

func (g *seqIDs) NewID() (string, error) {
	g.n++
	return fmt.Sprintf("acc-%d", g.n), nil
}

func rub(t *testing.T, amount string) money.Money {
	t.Helper()
	a, err := money.Parse(amount)
	if err != nil {
		t.Fatal(err)
	}
	return money.Money{Amount: a, Currency: "RUB"}
}

func sameMoney(a, b money.Money) bool {
	return a.Currency == b.Currency && a.Amount.Cmp(b.Amount) == 0
}

func newSyncFixture(t *testing.T) (*Service, *syncStore, *syncClient) {
	t.Helper()
	store := &syncStore{
		conn: domain.BankConnection{ID: "conn-1", UserID: testUser, BankID: mockID, BankCode: mockbank,
			Status: domain.ConnectionActive, Version: 1},
		accounts: map[domain.AccountID]domain.Account{},
	}
	asOf := syncNow.Add(-time.Hour)
	client := &syncClient{
		accounts: []BankAccount{
			{ExternalID: "ext-1", Number: "40817810000000000001", Name: "Текущий", Type: domain.AccountCurrent, Status: domain.AccountActive, Currency: "RUB"},
			{ExternalID: "ext-2", Number: "40817810000000000002", Name: "Накопительный", Type: domain.AccountSavings, Status: domain.AccountActive, Currency: "RUB"},
		},
		balances: map[string]domain.BalanceSnapshot{
			"ext-1": {Value: rub(t, "1500.50"), AsOf: asOf},
			"ext-2": {Value: rub(t, "-20.00"), AsOf: asOf},
		},
	}
	svc := NewService(fakeBanks{}, store, map[domain.BankCode]BankClient{mockbank: client}, &seqIDs{}).
		WithSync(syncRunner{store}, func() time.Time { return syncNow })
	return svc, store, client
}

func imported(id domain.AccountID, number string) domain.Account {
	return domain.Account{ID: id, UserID: testUser, BankID: mockID, Number: number, Name: "Из выписки",
		Type: domain.AccountCurrent, Status: domain.AccountActive, Currency: "RUB"}
}

func TestSyncAccountsSavesAccountsAndBalances(t *testing.T) {
	svc, store, _ := newSyncFixture(t)

	res, err := svc.SyncAccounts(context.Background(), testUser, "conn-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.AccountsSynced != 2 || !res.SyncedAt.Equal(syncNow) {
		t.Fatalf("result = %+v", res)
	}
	got, _ := store.byExternal("ext-1")
	if got.ConnectionID != "conn-1" || got.UserID != testUser || got.Balance == nil ||
		!sameMoney(got.Balance.Value, rub(t, "1500.50")) || !got.Balance.AsOf.Equal(syncNow.Add(-time.Hour)) {
		t.Fatalf("account = %+v", got)
	}
	if store.conn.Status != domain.ConnectionActive || store.conn.LastSyncedAt == nil || !store.conn.LastSyncedAt.Equal(syncNow) {
		t.Fatalf("connection = %+v", store.conn)
	}
}

func TestSyncAccountsRepeatDoesNotDuplicate(t *testing.T) {
	svc, store, client := newSyncFixture(t)
	ctx := context.Background()
	if _, err := svc.SyncAccounts(ctx, testUser, "conn-1"); err != nil {
		t.Fatal(err)
	}
	first, _ := store.byExternal("ext-1")

	client.balances["ext-1"] = domain.BalanceSnapshot{Value: rub(t, "900.00"), AsOf: syncNow}
	if _, err := svc.SyncAccounts(ctx, testUser, "conn-1"); err != nil {
		t.Fatal(err)
	}
	got, _ := store.byExternal("ext-1")
	if len(store.accounts) != 2 || got.ID != first.ID {
		t.Fatalf("accounts=%d id=%q, want 2 and %q", len(store.accounts), got.ID, first.ID)
	}
	if !sameMoney(got.Balance.Value, rub(t, "900.00")) {
		t.Fatalf("balance = %+v, want 900.00 RUB", got.Balance.Value)
	}
}

func TestSyncAccountsBindsImportedAccount(t *testing.T) {
	tests := []struct {
		name      string
		existing  []domain.Account
		wantBound domain.AccountID
		wantTotal int
	}{
		{"single match is bound", []domain.Account{imported("imp-1", "40817810000000000001")}, "imp-1", 2},
		{"ambiguous match creates new", []domain.Account{
			imported("imp-1", "40817810000000000001"), imported("imp-2", "40817810000000000001"),
		}, "", 4},
		{"other number is not bound", []domain.Account{imported("imp-1", "40817810000000000099")}, "", 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, store, _ := newSyncFixture(t)
			for _, a := range tt.existing {
				store.accounts[a.ID] = a
			}

			if _, err := svc.SyncAccounts(context.Background(), testUser, "conn-1"); err != nil {
				t.Fatal(err)
			}
			got, _ := store.byExternal("ext-1")
			if len(store.accounts) != tt.wantTotal {
				t.Fatalf("accounts = %d, want %d", len(store.accounts), tt.wantTotal)
			}
			if tt.wantBound != "" && (got.ID != tt.wantBound || got.ConnectionID != "conn-1") {
				t.Fatalf("ext-1 = %+v, want bound to %s", got, tt.wantBound)
			}
			if tt.wantBound == "" {
				for _, a := range tt.existing {
					if store.accounts[a.ID].ExternalAccountID != "" {
						t.Fatalf("imported account %s must stay unbound", a.ID)
					}
				}
			}
		})
	}
}

func TestSyncAccountsKeepsDataOnFailure(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*syncStore, *syncClient)
		want  error
	}{
		{"bank unavailable", func(_ *syncStore, c *syncClient) { c.balanceErr = ErrBankUnavailable }, ErrBankUnavailable},
		{"balance in other currency", func(_ *syncStore, c *syncClient) {
			b := c.balances["ext-2"]
			b.Value.Currency = "USD"
			c.balances["ext-2"] = b
		}, ErrBankInvalidData},
		{"save fails", func(s *syncStore, _ *syncClient) { s.failUpsertOn = "ext-1" }, nil},
		{"concurrent sync", func(s *syncStore, _ *syncClient) { s.conflict = true }, ErrSyncInProgress},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, store, client := newSyncFixture(t)
			old := domain.Account{ID: "old", UserID: testUser, BankID: mockID, ExternalAccountID: "ext-1", Name: "Старый"}
			store.accounts["old"] = old
			tt.setup(store, client)

			_, err := svc.SyncAccounts(context.Background(), testUser, "conn-1")
			if err == nil || (tt.want != nil && !errors.Is(err, tt.want)) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if len(store.accounts) != 1 || store.accounts["old"] != old {
				t.Fatalf("accounts changed: %+v", store.accounts)
			}
			if store.conn.Version != 1 || store.conn.LastSyncedAt != nil {
				t.Fatalf("connection changed: %+v", store.conn)
			}
		})
	}
}

func TestSyncAccountsRollsBackWhenLaterAccountFails(t *testing.T) {
	svc, store, _ := newSyncFixture(t)
	imp := imported("imp-1", "40817810000000000001")
	store.accounts[imp.ID] = imp
	store.failUpsertOn = "ext-2"

	if _, err := svc.SyncAccounts(context.Background(), testUser, "conn-1"); err == nil {
		t.Fatal("want error from second account")
	}
	if len(store.accounts) != 1 || store.accounts["imp-1"] != imp {
		t.Fatalf("accounts changed: %+v", store.accounts)
	}
	if store.conn.Version != 1 || store.conn.LastSyncedAt != nil {
		t.Fatalf("connection changed: %+v", store.conn)
	}
}

func TestSyncAccountsRejectsConnection(t *testing.T) {
	tests := []struct {
		name   string
		user   domain.UserID
		status domain.ConnectionStatusID
		want   error
	}{
		{"foreign connection", otherUser, domain.ConnectionActive, ErrConnectionNotFound},
		{"disconnected", testUser, domain.ConnectionDisconnected, ErrConnectionNotSyncable},
		{"pending", testUser, domain.ConnectionPending, ErrConnectionNotSyncable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, store, client := newSyncFixture(t)
			store.conn.Status = tt.status

			if _, err := svc.SyncAccounts(context.Background(), tt.user, "conn-1"); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if client.accountCalls != 0 {
				t.Fatalf("bank must not be called, calls = %d", client.accountCalls)
			}
		})
	}
}
