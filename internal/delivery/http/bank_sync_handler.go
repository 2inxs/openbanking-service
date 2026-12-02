package httpdelivery

import (
	"context"
	"net/http"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/usecase/banksync"
)

const syncTimeout = 25 * time.Second

type SyncReportResponse struct {
	ConnectionID             string                   `json:"connection_id"`
	AccountsSynced           int                      `json:"accounts_synced"`
	TransactionsImported     int                      `json:"transactions_imported"`
	TransactionsSkipped      int                      `json:"transactions_skipped"`
	TransactionsUpdated      int                      `json:"transactions_updated"`
	TransactionsConflicted   int                      `json:"transactions_conflicted"`
	StatusConflicts          []StatusConflictResponse `json:"status_conflicts,omitempty"`
	PendingRecheckIncomplete bool                     `json:"pending_recheck_incomplete"`
	SyncedAt                 time.Time                `json:"synced_at"`
}

type StatusConflictResponse struct {
	AccountID     string `json:"account_id"`
	TransactionID string `json:"transaction_id"`
	StoredStatus  string `json:"stored_status"`
	BankStatus    string `json:"bank_status"`
}

type BankSyncHandler struct {
	uc          *banksync.Service
	currentUser func(*http.Request) domain.UserID
}

func NewBankSyncHandler(uc *banksync.Service, currentUser func(*http.Request) domain.UserID) *BankSyncHandler {
	return &BankSyncHandler{uc: uc, currentUser: currentUser}
}

func (h *BankSyncHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/bank-connections/{connectionId}/sync", h.Sync)
}

func (h *BankSyncHandler) Sync(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("connectionId")
	if !isUUID(id) {
		writeUsecaseError(w, r, banksync.ErrConnectionNotFound)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), syncTimeout)
	defer cancel()
	res, err := h.uc.SyncConnection(ctx, h.currentUser(r), domain.BankConnectionID(id))
	if err != nil {
		writeUsecaseError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSyncReport(res))
}

func toSyncReport(r banksync.SyncResult) SyncReportResponse {
	var conflicts []StatusConflictResponse
	for _, conflict := range r.StatusConflicts {
		conflicts = append(conflicts, StatusConflictResponse{string(conflict.AccountID), string(conflict.TransactionID), txStatusNames[conflict.StoredStatus], txStatusNames[conflict.BankStatus]})
	}
	return SyncReportResponse{
		ConnectionID:             string(r.ConnectionID),
		AccountsSynced:           r.AccountsSynced,
		TransactionsImported:     r.TransactionsImported,
		TransactionsSkipped:      r.TransactionsSkipped,
		TransactionsUpdated:      r.TransactionsUpdated,
		TransactionsConflicted:   r.TransactionsConflicted,
		StatusConflicts:          conflicts,
		PendingRecheckIncomplete: r.PendingRecheckIncomplete,
		SyncedAt:                 r.SyncedAt.UTC(),
	}
}
