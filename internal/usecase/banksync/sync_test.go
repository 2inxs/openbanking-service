package banksync

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/domain/money"
	"github.com/2inxs/openbanking-service/internal/usecase/transaction"
)

var syncNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

type syncStore struct {
	conn         domain.BankConnection
	accounts     map[domain.AccountID]domain.Account
	failUpsertOn string
	conflict     bool
	transactions map[string]transaction.Record
	failCreateOn string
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

type syncTransactions struct{ *syncStore }

func (r syncTransactions) UpdateFromBank(_ context.Context, _ domain.UserID, incoming transaction.Record) (transaction.Record, error) {
	key := txKey(incoming.Transaction.AccountID, incoming.DeduplicationKey)
	old, ok := r.transactions[key]
	if !ok {
		return transaction.Record{}, transaction.ErrNotFound
	}
	if r.failCreateOn == incoming.Transaction.ExternalTransactionID {
		return transaction.Record{}, errors.New("db is down")
	}
	incoming.OccurredAt = old.OccurredAt
	incoming.Transaction.Source = old.Transaction.Source
	incoming.Transaction.StatementImportID = old.Transaction.StatementImportID
	r.transactions[key] = incoming
	return incoming, nil
}

func (s *syncStore) PendingBatch(_ context.Context, _ domain.UserID, _ domain.BankConnectionID, before time.Time, version int64, limit int) (PendingBatch, error) {
	var records []transaction.Record
	for _, record := range s.transactions {
		if record.Transaction.Status == domain.TransactionPending && record.OccurredAt.Before(before) {
			records = append(records, record)
		}
	}
	if len(records) == 0 {
		return PendingBatch{}, nil
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Transaction.ID < records[j].Transaction.ID })
	pages := (len(records)-1)/limit + 1
	start := int(version%int64(pages)) * limit
	end := start + limit
	if end > len(records) {
		end = len(records)
	}
	result := PendingBatch{Deferred: len(records) > limit, Cycle: version / int64(pages)}
	for _, record := range records[start:end] {
		account := s.accounts[record.Transaction.AccountID]
		result.Items = append(result.Items, PendingTransaction{record.Transaction.AccountID, account.ExternalAccountID, record.Transaction.ExternalTransactionID, record.OccurredAt})
	}
	return result, nil
}

func txKey(account domain.AccountID, key string) string { return string(account) + "|" + key }

func (r syncTransactions) Create(_ context.Context, _ domain.UserID, rec transaction.Record) (transaction.Record, error) {
	if r.failCreateOn != "" && rec.Transaction.ExternalTransactionID == r.failCreateOn {
		return transaction.Record{}, errors.New("db is down")
	}
	r.transactions[txKey(rec.Transaction.AccountID, rec.DeduplicationKey)] = rec
	return rec, nil
}

func (r syncTransactions) GetByDeduplicationKey(_ context.Context, _ domain.UserID, account domain.AccountID, key string) (transaction.Record, error) {
	rec, ok := r.transactions[txKey(account, key)]
	if !ok {
		return transaction.Record{}, transaction.ErrNotFound
	}
	return rec, nil
}

func (syncTransactions) GetByExternalID(context.Context, domain.UserID, domain.AccountID, string) (transaction.Record, error) {
	panic("not used")
}

func (syncTransactions) List(context.Context, domain.UserID, transaction.Filter) (transaction.Page, error) {
	panic("not used")
}

type syncRunner struct{ store *syncStore }

func (r syncRunner) Within(_ context.Context, fn func(Repositories) error) error {
	saved := *r.store
	saved.accounts = make(map[domain.AccountID]domain.Account, len(r.store.accounts))
	for k, v := range r.store.accounts {
		saved.accounts[k] = v
	}
	saved.transactions = make(map[string]transaction.Record, len(r.store.transactions))
	for k, v := range r.store.transactions {
		saved.transactions[k] = v
	}
	repos := Repositories{Accounts: syncAccounts{r.store}, Connections: r.store, Transactions: syncTransactions{r.store}}
	if err := fn(repos); err != nil {
		*r.store = saved
		return err
	}
	return nil
}

type syncClient struct {
	accounts     []BankAccount
	balances     map[string]domain.BalanceSnapshot
	balanceErr   error
	accountCalls int
	transactions map[string][]BankTransaction
	txErr        error
	from, to     time.Time
	beforeTxErr  func() // вызывается перед возвратом txErr: имитирует то, что успело произойти, пока банк «висел»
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

// Transactions, как настоящий банк, возвращает только операции из периода [from, to).
func (c *syncClient) Transactions(_ context.Context, account string, from, to time.Time) ([]BankTransaction, error) {
	c.from, c.to = from, to
	if c.txErr != nil {
		if c.beforeTxErr != nil {
			c.beforeTxErr()
		}
		return nil, c.txErr
	}
	var result []BankTransaction
	for _, tx := range c.transactions[account] {
		if date := occurredAt(tx); !date.Before(from) && date.Before(to) {
			result = append(result, tx)
		}
	}
	return result, nil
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
		accounts:     map[domain.AccountID]domain.Account{},
		transactions: map[string]transaction.Record{},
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
		transactions: map[string][]BankTransaction{
			"ext-1": {bankTx(t, "tx-1", "-300.00"), bankTx(t, "tx-2", "-300.00")},
		},
	}
	svc := NewService(fakeBanks{}, store, map[domain.BankCode]BankClient{mockbank: client}, &seqIDs{}).
		WithSync(syncRunner{store}, func() time.Time { return syncNow }).WithPendingReader(store)
	return svc, store, client
}

func bankTx(t *testing.T, id, amount string) BankTransaction {
	t.Helper()
	booked := syncNow.Add(-2 * time.Hour)
	return BankTransaction{ExternalID: id, Status: domain.TransactionBooked, RawStatus: "Booked",
		Value: rub(t, amount), BookedAt: &booked, Description: "Кофе"}
}

func imported(id domain.AccountID, number string) domain.Account {
	return domain.Account{ID: id, UserID: testUser, BankID: mockID, Number: number, Name: "Из выписки",
		Type: domain.AccountCurrent, Status: domain.AccountActive, Currency: "RUB"}
}

func TestSyncConnectionSavesAccountsAndBalances(t *testing.T) {
	svc, store, _ := newSyncFixture(t)

	res, err := svc.SyncConnection(context.Background(), testUser, "conn-1")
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

func TestSyncConnectionRepeatDoesNotDuplicate(t *testing.T) {
	svc, store, client := newSyncFixture(t)
	ctx := context.Background()
	if _, err := svc.SyncConnection(ctx, testUser, "conn-1"); err != nil {
		t.Fatal(err)
	}
	first, _ := store.byExternal("ext-1")

	client.balances["ext-1"] = domain.BalanceSnapshot{Value: rub(t, "900.00"), AsOf: syncNow}
	if _, err := svc.SyncConnection(ctx, testUser, "conn-1"); err != nil {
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

func TestSyncConnectionImportsTransactionsOnce(t *testing.T) {
	svc, store, client := newSyncFixture(t)
	ctx := context.Background()

	res, err := svc.SyncConnection(ctx, testUser, "conn-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.TransactionsImported != 2 || res.TransactionsSkipped != 0 || len(store.transactions) != 2 {
		t.Fatalf("first sync: %+v, stored %d", res, len(store.transactions))
	}
	acc, _ := store.byExternal("ext-1")
	for _, rec := range store.transactions {
		tx := rec.Transaction
		if tx.AccountID != acc.ID || tx.Source != domain.SourceOpenBanking || !rec.OccurredAt.Equal(*tx.BookedAt) {
			t.Fatalf("record = %+v", rec)
		}
	}

	client.transactions["ext-1"] = append(client.transactions["ext-1"], bankTx(t, "tx-3", "1000.00"))
	res, err = svc.SyncConnection(ctx, testUser, "conn-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.TransactionsImported != 1 || res.TransactionsSkipped != 2 || len(store.transactions) != 3 {
		t.Fatalf("repeat sync: %+v, stored %d", res, len(store.transactions))
	}
}

func TestSyncConnectionTransactionsWindow(t *testing.T) {
	svc, store, client := newSyncFixture(t)

	if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
		t.Fatal(err)
	}
	if !client.from.Equal(syncNow.Add(-firstSyncWindow)) || !client.to.Equal(syncNow) {
		t.Fatalf("first window = [%v, %v)", client.from, client.to)
	}

	last := syncNow.Add(-24 * time.Hour)
	store.conn.LastSyncedAt = &last
	if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
		t.Fatal(err)
	}
	if !client.from.Equal(last.Add(-transactionsLookback)) {
		t.Fatalf("repeat window from = %v, want %v", client.from, last.Add(-transactionsLookback))
	}
}

func TestSyncConnectionSkipsTransactionWithoutExternalID(t *testing.T) {
	svc, store, client := newSyncFixture(t)
	client.transactions["ext-1"] = []BankTransaction{bankTx(t, "", "-50.00")}

	res, err := svc.SyncConnection(context.Background(), testUser, "conn-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.TransactionsImported != 0 || res.TransactionsSkipped != 1 || len(store.transactions) != 0 {
		t.Fatalf("result = %+v, stored %d", res, len(store.transactions))
	}
}

func TestSyncConnectionBindsImportedAccount(t *testing.T) {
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

			if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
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

func TestSyncConnectionKeepsDataOnFailure(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(*syncStore, *syncClient)
		want     error
		wantCode string
	}{
		{"bank unavailable", func(_ *syncStore, c *syncClient) { c.balanceErr = ErrBankUnavailable },
			ErrBankUnavailable, SyncErrorBankUnavailable},
		{"bank rejected token", func(_ *syncStore, c *syncClient) { c.balanceErr = ErrBankUnauthorized },
			ErrBankUnauthorized, SyncErrorBankUnauthorized},
		{"balance in other currency", func(_ *syncStore, c *syncClient) {
			b := c.balances["ext-2"]
			b.Value.Currency = "USD"
			c.balances["ext-2"] = b
		}, ErrBankInvalidData, SyncErrorBankInvalidData},
		{"save fails", func(s *syncStore, _ *syncClient) { s.failUpsertOn = "ext-1" }, nil, SyncErrorFailed},
		{"transactions unavailable", func(_ *syncStore, c *syncClient) { c.txErr = ErrBankUnavailable },
			ErrBankUnavailable, SyncErrorBankUnavailable},
		{"transaction in other currency", func(_ *syncStore, c *syncClient) {
			c.transactions["ext-1"][0].Value.Currency = "USD"
		}, ErrBankInvalidData, SyncErrorBankInvalidData},
		{"second transaction fails", func(s *syncStore, _ *syncClient) { s.failCreateOn = "tx-2" }, nil, SyncErrorFailed},
		{"concurrent sync", func(s *syncStore, _ *syncClient) { s.conflict = true }, ErrSyncInProgress, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, store, client := newSyncFixture(t)
			old := domain.Account{ID: "old", UserID: testUser, BankID: mockID, ExternalAccountID: "ext-1", Name: "Старый"}
			store.accounts["old"] = old
			tt.setup(store, client)

			_, err := svc.SyncConnection(context.Background(), testUser, "conn-1")
			if err == nil || (tt.want != nil && !errors.Is(err, tt.want)) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if len(store.accounts) != 1 || store.accounts["old"] != old || len(store.transactions) != 0 {
				t.Fatalf("data changed: accounts=%+v transactions=%d", store.accounts, len(store.transactions))
			}
			if store.conn.LastSyncedAt != nil {
				t.Fatalf("last_synced_at changed: %v", store.conn.LastSyncedAt)
			}
			assertSyncFailureMark(t, store.conn, tt.wantCode)
		})
	}
}

func assertSyncFailureMark(t *testing.T, conn domain.BankConnection, wantCode string) {
	t.Helper()
	if wantCode == "" {
		if conn.Version != 1 || conn.Status != domain.ConnectionActive {
			t.Fatalf("connection changed: %+v", conn)
		}
		return
	}
	if conn.Status != domain.ConnectionError || conn.LastSyncError != wantCode || conn.Version != 2 {
		t.Fatalf("connection = %+v, want error %q", conn, wantCode)
	}
}

func TestSyncConnectionRollsBackWhenLaterAccountFails(t *testing.T) {
	svc, store, _ := newSyncFixture(t)
	imp := imported("imp-1", "40817810000000000001")
	store.accounts[imp.ID] = imp
	store.failUpsertOn = "ext-2"

	if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err == nil {
		t.Fatal("want error from second account")
	}
	if len(store.accounts) != 1 || store.accounts["imp-1"] != imp {
		t.Fatalf("accounts changed: %+v", store.accounts)
	}
	if store.conn.LastSyncedAt != nil {
		t.Fatalf("last_synced_at changed: %v", store.conn.LastSyncedAt)
	}
	assertSyncFailureMark(t, store.conn, SyncErrorFailed)
}

func TestSyncConnectionClearsPreviousError(t *testing.T) {
	svc, store, _ := newSyncFixture(t)
	store.conn.Status, store.conn.LastSyncError = domain.ConnectionError, SyncErrorBankUnavailable

	if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
		t.Fatal(err)
	}
	if store.conn.Status != domain.ConnectionActive || store.conn.LastSyncError != "" {
		t.Fatalf("connection = %+v", store.conn)
	}
}

func TestSyncConnectionRejectsConnection(t *testing.T) {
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

			if _, err := svc.SyncConnection(context.Background(), tt.user, "conn-1"); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if client.accountCalls != 0 {
				t.Fatalf("bank must not be called, calls = %d", client.accountCalls)
			}
			if store.conn.Version != 1 || store.conn.Status != tt.status {
				t.Fatalf("connection changed: %+v", store.conn)
			}
		})
	}
}

func TestSyncConnectionLoadsFullHistoryForNewAccount(t *testing.T) {
	svc, store, client := newSyncFixture(t)
	yesterday := syncNow.Add(-24 * time.Hour)
	store.conn.LastSyncedAt = &yesterday
	store.accounts["acc-known"] = domain.Account{ID: "acc-known", UserID: testUser, BankID: mockID,
		ConnectionID: "conn-1", ExternalAccountID: "ext-1", Currency: "RUB"}

	monthAgo := syncNow.Add(-30 * 24 * time.Hour)
	old := func(id string) BankTransaction {
		tx := bankTx(t, id, "-100.00")
		tx.BookedAt = &monthAgo
		return tx
	}
	client.transactions = map[string][]BankTransaction{
		"ext-1": {old("tx-known-old")},
		"ext-2": {old("tx-new-old")},
	}

	res, err := svc.SyncConnection(context.Background(), testUser, "conn-1")
	if err != nil {
		t.Fatal(err)
	}
	if res.TransactionsImported != 1 || len(store.transactions) != 1 {
		t.Fatalf("result = %+v, stored %d; want only the new account's old transaction", res, len(store.transactions))
	}
	for _, rec := range store.transactions {
		if rec.Transaction.ExternalTransactionID != "tx-new-old" {
			t.Fatalf("stored %q, want tx-new-old", rec.Transaction.ExternalTransactionID)
		}
	}
}

func TestSyncConnectionLateFailureKeepsNewerState(t *testing.T) {
	syncedByB := syncNow.Add(-time.Minute)
	tests := []struct {
		name  string
		apply func(*domain.BankConnection)
		check func(*testing.T, domain.BankConnection)
	}{
		{"another sync succeeded", func(c *domain.BankConnection) {
			c.Status, c.LastSyncedAt, c.LastSyncError = domain.ConnectionActive, &syncedByB, ""
		}, func(t *testing.T, c domain.BankConnection) {
			if c.Status != domain.ConnectionActive || c.LastSyncError != "" || c.LastSyncedAt == nil || !c.LastSyncedAt.Equal(syncedByB) {
				t.Fatalf("connection = %+v, want result of the successful sync", c)
			}
		}},
		{"connection disconnected", func(c *domain.BankConnection) {
			c.Status = domain.ConnectionDisconnected
		}, func(t *testing.T, c domain.BankConnection) {
			if c.Status != domain.ConnectionDisconnected || c.LastSyncError != "" {
				t.Fatalf("connection = %+v, want disconnected", c)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, store, client := newSyncFixture(t)
			client.txErr = ErrBankUnavailable
			client.beforeTxErr = func() {
				tt.apply(&store.conn)
				store.conn.Version++
			}

			if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); !errors.Is(err, ErrBankUnavailable) {
				t.Fatalf("err = %v, want ErrBankUnavailable", err)
			}
			tt.check(t, store.conn)
		})
	}
}
