package httpdelivery

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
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

type cursorBinding struct {
	userID    string
	accountID string
	status    string
	from      string
	to        string
}

type TransactionHandler struct {
	uc           *transaction.Service
	currentUser  func(*http.Request) domain.UserID
	cursorSecret []byte
}

func NewTransactionHandler(uc *transaction.Service, currentUser func(*http.Request) domain.UserID, signingSecret ...[]byte) *TransactionHandler {
	var secret []byte
	if len(signingSecret) > 0 && len(signingSecret[0]) > 0 {
		secret = append([]byte(nil), signingSecret[0]...)
	} else {
		secret = make([]byte, 32)
		_, _ = rand.Read(secret)
	}
	return &TransactionHandler{
		uc:           uc,
		currentUser:  currentUser,
		cursorSecret: secret,
	}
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
	var normFrom, normTo string
	if rawFrom := strings.TrimSpace(q.Get("from")); rawFrom != "" {
		parsed, err := time.Parse(time.RFC3339, rawFrom)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation.invalid_from", "Некорректный формат from, ожидается RFC3339")
			return
		}
		u := parsed.UTC()
		fromPtr = &u
		normFrom = u.Format(time.RFC3339Nano)
	}
	if rawTo := strings.TrimSpace(q.Get("to")); rawTo != "" {
		parsed, err := time.Parse(time.RFC3339, rawTo)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation.invalid_to", "Некорректный формат to, ожидается RFC3339")
			return
		}
		u := parsed.UTC()
		toPtr = &u
		normTo = u.Format(time.RFC3339Nano)
	}

	var statusPtr *domain.TransactionStatusID
	var normStatus string
	if rawStatus := strings.TrimSpace(q.Get("status")); rawStatus != "" {
		var st domain.TransactionStatusID
		switch rawStatus {
		case "pending":
			st = domain.TransactionPending
		case "booked":
			st = domain.TransactionBooked
		case "rejected":
			st = domain.TransactionRejected
		default:
			writeError(w, http.StatusBadRequest, "validation.invalid_status", "Некорректный статус операции")
			return
		}
		statusPtr = &st
		normStatus = rawStatus
	}

	uid := h.currentUser(r)
	bind := cursorBinding{
		userID:    string(uid),
		accountID: accountID,
		status:    normStatus,
		from:      normFrom,
		to:        normTo,
	}

	var afterCursor *transaction.Cursor
	if rawCursor := strings.TrimSpace(q.Get("cursor")); rawCursor != "" {
		c, ok := h.decodeSignedCursor(rawCursor, bind)
		if !ok {
			writeError(w, http.StatusBadRequest, "validation.invalid_cursor", "Некорректный или неподписанный курсор пагинации")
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
		UserID:    uid,
		AccountID: domain.AccountID(accountID),
		From:      fromPtr,
		To:        toPtr,
		Status:    statusPtr,
		After:     afterCursor,
		Limit:     limit,
	})
	if err != nil {
		writeUsecaseError(w, r, err)
		return
	}

	items := make([]TransactionResponse, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, toTransactionResponse(it))
	}

	var nextCursor *string
	if res.Next != nil {
		encoded := h.encodeSignedCursor(*res.Next, bind)
		nextCursor = &encoded
	}

	writeJSON(w, http.StatusOK, TransactionsListResponse{
		Items:      items,
		NextCursor: nextCursor,
		HasMore:    res.Next != nil,
	})
}

func (h *TransactionHandler) computeCursorMAC(payload string, bind cursorBinding) []byte {
	mac := hmac.New(sha256.New, h.cursorSecret)
	mac.Write([]byte("cursor:v1|"))
	mac.Write([]byte(bind.userID))
	mac.Write([]byte("|"))
	mac.Write([]byte(bind.accountID))
	mac.Write([]byte("|"))
	mac.Write([]byte(bind.status))
	mac.Write([]byte("|"))
	mac.Write([]byte(bind.from))
	mac.Write([]byte("|"))
	mac.Write([]byte(bind.to))
	mac.Write([]byte("|"))
	mac.Write([]byte(payload))
	return mac.Sum(nil)
}

func (h *TransactionHandler) encodeSignedCursor(c transaction.Cursor, bind cursorBinding) string {
	raw := c.OccurredAt.UTC().Format(time.RFC3339Nano) + "|" + string(c.ID)
	payload := base64.RawURLEncoding.EncodeToString([]byte(raw))
	sig := base64.RawURLEncoding.EncodeToString(h.computeCursorMAC(payload, bind))
	return payload + "." + sig
}

func (h *TransactionHandler) decodeSignedCursor(token string, bind cursorBinding) (transaction.Cursor, bool) {
	payload, sigB64, ok := strings.Cut(token, ".")
	if !ok || payload == "" || sigB64 == "" {
		return transaction.Cursor{}, false
	}
	gotSig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil {
		return transaction.Cursor{}, false
	}
	wantSig := h.computeCursorMAC(payload, bind)
	if !hmac.Equal(gotSig, wantSig) {
		return transaction.Cursor{}, false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(payload)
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
