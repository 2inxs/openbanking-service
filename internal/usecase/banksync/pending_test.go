package banksync

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
)

type pendingWindowClient struct{ *syncClient }

func (c pendingWindowClient) Transactions(ctx context.Context, account string, from, to time.Time) ([]BankTransaction, error) {
	all, err := c.syncClient.Transactions(ctx, account, from, to)
	if err != nil {
		return nil, err
	}
	var result []BankTransaction
	for _, tx := range all {
		date := occurredAt(tx)
		if !date.Before(from) && date.Before(to) {
			result = append(result, tx)
		}
	}
	return result, nil
}

func TestSyncUpdatesPendingAndPreservesFeedIdentity(t *testing.T) {
	for _, terminal := range []domain.TransactionStatusID{domain.TransactionBooked, domain.TransactionRejected} {
		t.Run(fmt.Sprint(terminal), func(t *testing.T) {
			svc, store, client := newSyncFixture(t)
			svc.clients[mockbank] = pendingWindowClient{client}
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
			if _, err := svc.SyncConnection(context.Background(), testUser, "conn-1"); err != nil {
				t.Fatal(err)
			}
			if !client.from.Equal(oldDate) {
				t.Fatalf("pending dropped outside window: from=%v", client.from)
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
			client.transactions["ext-1"] = []BankTransaction{tx}
			svc.clients[mockbank] = client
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
