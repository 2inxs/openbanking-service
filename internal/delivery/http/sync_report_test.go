package httpdelivery

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/usecase/banksync"
)

func TestSyncReportIncludesUpdatesAndConflicts(t *testing.T) {
	response := toSyncReport(banksync.SyncResult{ConnectionID: "connection", TransactionsUpdated: 2, TransactionsConflicted: 1, PendingRecheckIncomplete: true,
		StatusConflicts: []banksync.StatusConflict{{AccountID: "account", TransactionID: "transaction", StoredStatus: domain.TransactionBooked, BankStatus: domain.TransactionRejected}}})
	raw, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"transactions_updated":2`, `"transactions_conflicted":1`, `"pending_recheck_incomplete":true`, `"stored_status":"booked"`, `"bank_status":"rejected"`, `"transaction_id":"transaction"`} {
		if !strings.Contains(string(raw), field) {
			t.Fatalf("missing %s: %s", field, raw)
		}
	}
}
