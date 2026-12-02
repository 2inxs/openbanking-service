package banksync

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
)

func TestSyncReportsTerminalConflictAndKeepsOtherOperations(t *testing.T) {
	svc, store, client := newSyncFixture(t)
	if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
		t.Fatal(err)
	}
	rejected := bankTx(t, "tx-1", "-300.00")
	rejected.Status = domain.TransactionRejected
	rejected.RawStatus = "Rejected"
	changed := bankTx(t, "tx-2", "-350.00")
	client.transactions["ext-1"] = []BankTransaction{rejected, changed, bankTx(t, "tx-new", "-1.00")}
	result, err := svc.SyncConnection(context.Background(), testUser, "conn-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.TransactionsConflicted != 1 || result.TransactionsUpdated != 1 || result.TransactionsImported != 1 || result.TransactionsSkipped != 0 || len(result.StatusConflicts) != 1 || len(store.transactions) != 3 {
		t.Fatalf("result=%+v transactions=%d", result, len(store.transactions))
	}
	for _, record := range store.transactions {
		if record.Transaction.ExternalTransactionID == "tx-1" && record.Transaction.Status != domain.TransactionBooked {
			t.Fatal("booked replaced despite conflict")
		}
	}
	if result.StatusConflicts[0].StoredStatus != domain.TransactionBooked || result.StatusConflicts[0].BankStatus != domain.TransactionRejected || store.conn.Status != domain.ConnectionActive {
		t.Fatalf("result=%+v", result)
	}
	client.transactions["ext-1"] = []BankTransaction{changed, bankTx(t, "tx-new", "-1.00")}
	result, err = svc.SyncConnection(context.Background(), testUser, "conn-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.TransactionsUpdated != 0 || result.TransactionsSkipped != 2 {
		t.Fatalf("unchanged report=%+v", result)
	}
}

type historicalBank struct {
	*syncClient
	cutoff     time.Time
	fail, wait bool
	calls      int
	requested  []string
	maxWindow  time.Duration
}

func (c *historicalBank) Transactions(ctx context.Context, account string, from, to time.Time) ([]BankTransaction, error) {
	if !from.Before(c.cutoff) {
		return c.syncClient.Transactions(ctx, account, from, to)
	}
	c.calls++
	c.requested = append(c.requested, account)
	if to.Sub(from) > c.maxWindow {
		c.maxWindow = to.Sub(from)
	}
	if c.wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if c.fail {
		return nil, ErrBankUnavailable
	}
	return c.syncClient.Transactions(ctx, account, from, to)
}

func TestPendingBudgetRotatesFirstAccountAndCachesSameWindow(t *testing.T) {
	_, _, client := newSyncFixture(t)
	date := syncNow.Add(-30 * 24 * time.Hour)
	cutoff := syncNow.Add(-transactionsLookback)
	items := []PendingTransaction{{ExternalAccountID: "ext-1", ExternalTransactionID: "one", Since: date}, {ExternalAccountID: "ext-2", ExternalTransactionID: "two", Since: date}}
	var first []string
	for cycle := int64(0); cycle < 2; cycle++ {
		bank := &historicalBank{syncClient: client, cutoff: cutoff, wait: true}
		accounts := []fetchedAccount{{account: client.accounts[0]}, {account: client.accounts[1]}}
		ctx, cancel := context.WithTimeout(context.Background(), persistenceReserve+100*time.Millisecond)
		incomplete := (&Service{}).reconcilePending(ctx, bank, accounts, PendingBatch{Items: items, Cycle: cycle}, cutoff)
		cancel()
		if !incomplete || len(bank.requested) != 1 {
			t.Fatalf("incomplete=%v requested=%v", incomplete, bank.requested)
		}
		first = append(first, bank.requested[0])
	}
	if first[0] == first[1] {
		t.Fatal("slow first account starves another account")
	}
	client.transactions["ext-1"] = nil
	for _, id := range []string{"one", "two"} {
		tx := bankTx(t, id, "-1.00")
		tx.BookedAt = &date
		client.transactions["ext-1"] = append(client.transactions["ext-1"], tx)
	}
	items[1].ExternalAccountID = "ext-1"
	bank := &historicalBank{syncClient: client, cutoff: cutoff}
	accounts := []fetchedAccount{{account: client.accounts[0]}}
	(&Service{}).reconcilePending(context.Background(), bank, accounts, PendingBatch{Items: items}, cutoff)
	if bank.calls != 1 || len(accounts[0].rechecks) != 2 {
		t.Fatalf("calls=%d rechecks=%d", bank.calls, len(accounts[0].rechecks))
	}
}

func TestHistoricalPendingFailureDoesNotBlockFreshData(t *testing.T) {
	for _, wait := range []bool{false, true} {
		t.Run(fmt.Sprint(wait), func(t *testing.T) {
			svc, store, client := newSyncFixture(t)
			old := syncNow.Add(-700 * 24 * time.Hour)
			// Seed an already saved pending outside the initial import horizon.
			if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
				t.Fatal(err)
			}
			account, _ := store.byExternal("ext-1")
			tx := bankTx(t, "vanished", "-100.00")
			tx.Status = domain.TransactionPending
			tx.BookedAt = nil
			tx.ValueAt = &old
			key, _, err := TransactionDeduplicationKey(account.ID, tx)
			if err != nil {
				t.Fatal(err)
			}
			store.transactions[txKey(account.ID, key)] = toTransactionRecord(account.ID, "old-pending", tx, key)
			bank := &historicalBank{syncClient: client, cutoff: syncNow.Add(-transactionsLookback), fail: !wait, wait: wait}
			svc.clients[mockbank] = bank
			client.transactions["ext-1"] = []BankTransaction{bankTx(t, "fresh", "-1.00")}
			ctx := context.Background()
			cancel := func() {}
			if wait {
				ctx, cancel = context.WithTimeout(ctx, persistenceReserve+100*time.Millisecond)
			}
			defer cancel()
			result, err := svc.SyncConnection(ctx, testUser, "conn-1")
			if err != nil {
				t.Fatal(err)
			}
			if result.TransactionsImported != 1 || !result.PendingRecheckIncomplete || bank.calls > pendingBatchSize || bank.maxWindow > pendingWindowSize || store.conn.Status != domain.ConnectionActive {
				t.Fatalf("result=%+v calls=%d window=%v", result, bank.calls, bank.maxWindow)
			}
			if len(store.transactions) != 4 {
				t.Fatalf("pending/fresh data lost: %d", len(store.transactions))
			}
		})
	}
}

func TestPendingBatchesRotatePastMissingOldest(t *testing.T) {
	svc, store, _ := newSyncFixture(t)
	if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
		t.Fatal(err)
	}
	account, _ := store.byExternal("ext-1")
	for i := 0; i < 12; i++ {
		date := syncNow.Add(-30 * 24 * time.Hour)
		tx := bankTx(t, fmt.Sprintf("old-%02d", i), "-1.00")
		tx.Status = domain.TransactionPending
		tx.BookedAt = nil
		tx.ValueAt = &date
		key, _, err := TransactionDeduplicationKey(account.ID, tx)
		if err != nil {
			t.Fatal(err)
		}
		store.transactions[txKey(account.ID, key)] = toTransactionRecord(account.ID, domain.TransactionID(fmt.Sprintf("pending-%02d", i)), tx, key)
	}
	seen := map[string]bool{}
	for version := int64(0); version < 3; version++ {
		batch, err := store.PendingBatch(context.Background(), testUser, "conn-1", syncNow.Add(-transactionsLookback), version, pendingBatchSize)
		if err != nil {
			t.Fatal(err)
		}
		if !batch.Deferred || len(batch.Items) > pendingBatchSize {
			t.Fatalf("batch=%+v", batch)
		}
		for _, item := range batch.Items {
			seen[item.ExternalTransactionID] = true
		}
	}
	if len(seen) != 12 {
		t.Fatalf("some pending starved: %d", len(seen))
	}
}

func TestPendingWindowsAdvanceWithoutLosingWindowsOnBudgetExhaustion(t *testing.T) {
	for batchSize := 1; batchSize <= pendingBatchSize; batchSize++ {
		for windows := int64(1); windows <= 64; windows++ {
			for item := 0; item < batchSize; item++ {
				visited := map[int64]bool{}
				for turn := int64(0); turn < windows; turn++ {
					cycle := int64(item) + turn*int64(batchSize)
					visited[pendingWindowIndex(cycle, batchSize, windows)] = true
				}
				if len(visited) != int(windows) {
					t.Fatalf("item=%d batch=%d windows=%d visited=%d", item, batchSize, windows, len(visited))
				}
			}
		}
	}
	visited := map[int64]bool{}
	for cycle := int64(0); cycle < 5; cycle++ {
		visited[pendingWindowIndex(cycle, 5, 5)] = true
	}
	if len(visited) != 5 {
		t.Fatal("full-budget sweeps repeat the same window")
	}
}

func TestPendingHistorySizeAloneDoesNotMarkRecheckIncomplete(t *testing.T) {
	_, _, client := newSyncFixture(t)
	client.transactions["ext-1"] = nil
	batch := PendingBatch{Items: []PendingTransaction{{ExternalAccountID: "ext-1", ExternalTransactionID: "missing", Since: syncNow.Add(-700 * 24 * time.Hour)}}}
	accounts := []fetchedAccount{{account: client.accounts[0]}}
	if (&Service{}).reconcilePending(context.Background(), client, accounts, batch, syncNow.Add(-transactionsLookback)) {
		t.Fatal("successful planned window reported as incomplete")
	}
	batch.Deferred = true
	if !(&Service{}).reconcilePending(context.Background(), client, accounts, batch, syncNow.Add(-transactionsLookback)) {
		t.Fatal("deferred pending was not reported")
	}
}
