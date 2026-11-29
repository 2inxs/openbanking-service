package httpdelivery

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/usecase/transaction"
)

var txSourceNames = map[domain.TransactionSourceID]string{
	domain.SourceOpenBanking: "open_banking",
	domain.SourceStatement:   "statement",
}

var txStatusNames = map[domain.TransactionStatusID]string{
	domain.TransactionPending:  "pending",
	domain.TransactionBooked:   "booked",
	domain.TransactionRejected: "rejected",
}

type TransactionResponse struct {
	ID                    string     `json:"id"`
	AccountID             string     `json:"account_id"`
	StatementImportID     *string    `json:"statement_import_id"`
	ExternalTransactionID *string    `json:"external_transaction_id"`
	Source                string     `json:"source"`
	Status                string     `json:"status"`
	Amount                string     `json:"amount"`
	Currency              string     `json:"currency"`
	OriginalAmount        *string    `json:"original_amount"`
	OriginalCurrency      *string    `json:"original_currency"`
	BookedAt              *time.Time `json:"booked_at"`
	ValueAt               *time.Time `json:"value_at"`
	OccurredAt            time.Time  `json:"occurred_at"`
	Description           string     `json:"description"`
	MerchantName          string     `json:"merchant_name"`
	MCC                   string     `json:"mcc"`
}

type TransactionsListResponse struct {
	Items      []TransactionResponse `json:"items"`
	NextCursor *string               `json:"next_cursor"`
	HasMore    bool                  `json:"has_more"`
}

type TransactionHandler struct {
	uc          *transaction.Service
	currentUser func(*http.Request) domain.UserID
}

func NewTransactionHandler(uc *transaction.Service, currentUser func(*http.Request) domain.UserID) *TransactionHandler {
	return &TransactionHandler{uc: uc, currentUser: currentUser}
}

func (h *TransactionHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/transactions", h.ListTransactions)
}

func (h *TransactionHandler) ListTransactions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	accountID := strings.TrimSpace(q.Get("account_id"))
	if accountID == "" {
		writeError(w, http.StatusBadRequest, "validation.account_id_required", "Не указан параметр account_id")
		return
	}
	if !isUUID(accountID) {
		writeUsecaseError(w, r, transaction.ErrAccountNotFound)
		return
	}

	var fromPtr, toPtr *time.Time
	if rawFrom := strings.TrimSpace(q.Get("from")); rawFrom != "" {
		parsed, err := time.Parse(time.RFC3339, rawFrom)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation.invalid_from", "Некорректный формат from, ожидается RFC3339")
			return
		}
		fromPtr = &parsed
	}
	if rawTo := strings.TrimSpace(q.Get("to")); rawTo != "" {
		parsed, err := time.Parse(time.RFC3339, rawTo)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation.invalid_to", "Некорректный формат to, ожидается RFC3339")
			return
		}
		toPtr = &parsed
	}

	var statusFilter string
	if rawStatus := strings.TrimSpace(q.Get("status")); rawStatus != "" {
		switch rawStatus {
		case "pending", "booked", "rejected":
			statusFilter = rawStatus
		default:
			writeError(w, http.StatusBadRequest, "validation.invalid_status", "Некорректный статус операции")
			return
		}
	}

	var afterCursor *transaction.Cursor
	if rawCursor := strings.TrimSpace(q.Get("cursor")); rawCursor != "" {
		c, ok := decodeCursor(rawCursor)
		if !ok {
			writeError(w, http.StatusBadRequest, "validation.invalid_cursor", "Некорректный курсор пагинации")
			return
		}
		afterCursor = &c
	}

	limit := 0
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > transaction.MaxLimit {
			writeError(w, http.StatusBadRequest, "validation.invalid_limit", "Параметр limit должен быть от 1 до 200")
			return
		}
		limit = parsed
	}

	res, err := h.uc.ListAccountTransactions(r.Context(), transaction.ListQuery{
		UserID:    h.currentUser(r),
		AccountID: domain.AccountID(accountID),
		From:      fromPtr,
		To:        toPtr,
		After:     afterCursor,
		Limit:     limit,
	})
	if err != nil {
		writeUsecaseError(w, r, err)
		return
	}

	items := make([]TransactionResponse, 0, len(res.Items))
	for _, it := range res.Items {
		if statusFilter != "" && txStatusNames[it.Status] != statusFilter {
			continue
		}
		items = append(items, toTransactionResponse(it))
	}

	var nextCursor *string
	if res.Next != nil {
		encoded := encodeCursor(*res.Next)
		nextCursor = &encoded
	}

	writeJSON(w, http.StatusOK, TransactionsListResponse{
		Items:      items,
		NextCursor: nextCursor,
		HasMore:    res.Next != nil,
	})
}

func encodeCursor(c transaction.Cursor) string {
	raw := c.OccurredAt.UTC().Format(time.RFC3339Nano) + "|" + string(c.ID)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCursor(token string) (transaction.Cursor, bool) {
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return transaction.Cursor{}, false
	}
	rawTime, rawID, ok := strings.Cut(string(decoded), "|")
	if !ok || !isUUID(rawID) {
		return transaction.Cursor{}, false
	}
	at, err := time.Parse(time.RFC3339Nano, rawTime)
	if err != nil {
		return transaction.Cursor{}, false
	}
	return transaction.Cursor{
		OccurredAt: at.UTC(),
		ID:         domain.TransactionID(rawID),
	}, true
}

func toTransactionResponse(it transaction.TransactionItem) TransactionResponse {
	resp := TransactionResponse{
		ID:           string(it.ID),
		AccountID:    string(it.AccountID),
		Source:       txSourceNames[it.Source],
		Status:       txStatusNames[it.Status],
		Amount:       it.Amount.String(),
		Currency:     string(it.Currency),
		OccurredAt:   it.OccurredAt.UTC(),
		Description:  it.Description,
		MerchantName: it.MerchantName,
		MCC:          it.MCC,
	}
	if it.StatementImportID != "" {
		v := string(it.StatementImportID)
		resp.StatementImportID = &v
	}
	if it.ExternalTransactionID != "" {
		v := it.ExternalTransactionID
		resp.ExternalTransactionID = &v
	}
	if it.OriginalAmount != nil {
		v := it.OriginalAmount.String()
		resp.OriginalAmount = &v
	}
	if it.OriginalCurrency != nil {
		v := string(*it.OriginalCurrency)
		resp.OriginalCurrency = &v
	}
	if it.BookedAt != nil {
		v := it.BookedAt.UTC()
		resp.BookedAt = &v
	}
	if it.ValueAt != nil {
		v := it.ValueAt.UTC()
		resp.ValueAt = &v
	}
	return resp
}
