package banksync

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
)

func TestSyncUpdatesPendingAndPreservesFeedIdentity(t *testing.T) {
	for _, terminal := range []domain.TransactionStatusID{domain.TransactionBooked, domain.TransactionRejected} {
		t.Run(fmt.Sprint(terminal), func(t *testing.T) {
			svc, store, client := newSyncFixture(t)
			tx := bankTx(t, "pending-tx", "-300.00")
			oldDate := syncNow.Add(-30 * 24 * time.Hour)
			tx.Status, tx.RawStatus, tx.BookedAt, tx.ValueAt = domain.TransactionPending, "Pending", nil, &oldDate
			client.transactions["ext-1"] = []BankTransaction{tx}
			if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
				t.Fatal(err)
			}
			if len(store.transactions) != 1 {
				t.Fatal("initial pending was not stored")
			}
			var beforeID domain.TransactionID
			for _, r := range store.transactions {
				beforeID = r.Transaction.ID
			}
			bookedDate := oldDate.Add(time.Hour)
			tx.Status, tx.RawStatus, tx.BookedAt = terminal, "Final", &bookedDate
			tx.Value = rub(t, "-350.00")
			client.transactions["ext-1"] = []BankTransaction{tx}
			updated := 0
			for attempt := 0; attempt < 8 && updated == 0; attempt++ {
				result, err := svc.SyncConnection(context.Background(), testUser, "conn-1")
				if err != nil {
					t.Fatal(err)
				}
				updated += result.TransactionsUpdated
				if client.to.Sub(client.from) > pendingWindowSize {
					t.Fatal("unbounded pending window")
				}
			}
			if updated != 1 {
				t.Fatal("pending was not reconciled within a sweep")
			}
			for _, r := range store.transactions {
				if r.Transaction.ID != beforeID || r.Transaction.Status != terminal || !r.OccurredAt.Equal(oldDate) || r.Transaction.Value.Amount.String() != "-350.0000" {
					t.Fatalf("record=%+v", r)
				}
			}
			if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
				t.Fatal(err)
			}
			if len(store.transactions) != 1 {
				t.Fatal("duplicate created")
			}
			tx.Status, tx.RawStatus, tx.BookedAt = domain.TransactionPending, "Pending", nil
			recentDate := syncNow.Add(-time.Hour)
			tx.ValueAt = &recentDate
			client.transactions["ext-1"] = []BankTransaction{tx}
			if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
				t.Fatal(err)
			}
			for _, r := range store.transactions {
				if r.Transaction.Status != terminal {
					t.Fatal("stale pending replaced final status")
				}
			}
		})
	}
}

func TestSyncReconcilesOldPendingAndBackfillsNewAccount(t *testing.T) {
	svc, store, client := newSyncFixture(t)
	allAccounts := client.accounts
	client.accounts = allAccounts[:1]
	oldDate := syncNow.Add(-30 * 24 * time.Hour)
	pending := bankTx(t, "pending-old", "-300.00")
	pending.Status, pending.RawStatus, pending.BookedAt, pending.ValueAt = domain.TransactionPending, "Pending", nil, &oldDate
	client.transactions["ext-1"] = []BankTransaction{pending}
	if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
		t.Fatal(err)
	}
	var localID domain.TransactionID
	for _, record := range store.transactions {
		localID = record.Transaction.ID
	}
	client.accounts = allAccounts
	pending.Status, pending.RawStatus, pending.BookedAt = domain.TransactionBooked, "Booked", &oldDate
	client.transactions["ext-1"] = []BankTransaction{pending}
	newAccountTx := bankTx(t, "new-account-old-tx", "-100.00")
	newAccountTx.BookedAt = &oldDate
	client.transactions["ext-2"] = []BankTransaction{newAccountTx}
	imported, updated := 0, 0
	for attempt := 0; attempt < 8 && updated == 0; attempt++ {
		result, err := svc.SyncConnection(context.Background(), testUser, "conn-1")
		if err != nil {
			t.Fatal(err)
		}
		imported += result.TransactionsImported
		updated += result.TransactionsUpdated
	}
	if imported != 1 || updated != 1 || len(store.transactions) != 2 || len(store.accounts) != 2 {
		t.Fatalf("imported=%d updated=%d", imported, updated)
	}
	for _, record := range store.transactions {
		if record.Transaction.ExternalTransactionID == "pending-old" &&
			(record.Transaction.ID != localID || record.Transaction.Status != domain.TransactionBooked || !record.OccurredAt.Equal(oldDate)) {
			t.Fatalf("pending identity/status changed: %+v", record)
		}
	}
}

func TestSyncRollsBackPendingUpdateWhenLaterWriteFails(t *testing.T) {
	svc, store, client := newSyncFixture(t)
	tx := bankTx(t, "pending-tx", "-300.00")
	tx.Status = domain.TransactionPending
	client.transactions["ext-1"] = []BankTransaction{tx}
	if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
		t.Fatal(err)
	}
	tx.Status = domain.TransactionBooked
	client.transactions["ext-1"] = []BankTransaction{tx, bankTx(t, "failure", "-1.00")}
	store.failCreateOn = "failure"
	if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err == nil {
		t.Fatal("expected failure")
	}
	for _, r := range store.transactions {
		if r.Transaction.Status != domain.TransactionPending {
			t.Fatal("partial update committed")
		}
	}
}
