package httpdelivery

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/usecase/account"
)

var accountTypeNames = map[domain.AccountTypeID]string{
	domain.AccountCurrent:     "current",
	domain.AccountCreditCard:  "credit_card",
	domain.AccountSavings:     "savings",
	domain.AccountDeposit:     "deposit",
	domain.AccountTypeUnknown: "unknown",
}

var accountStatusNames = map[domain.AccountStatusID]string{
	domain.AccountActive:        "active",
	domain.AccountClosed:        "closed",
	domain.AccountStatusUnknown: "unknown",
}

type AccountResponse struct {
	ID                string     `json:"id"`
	BankCode          string     `json:"bank_code"`
	ConnectionID      *string    `json:"connection_id"`
	ExternalAccountID *string    `json:"external_account_id"`
	Number            string     `json:"number"`
	Name              string     `json:"name"`
	Type              string     `json:"type"`
	Status            string     `json:"status"`
	Currency          string     `json:"currency"`
	Balance           *string    `json:"balance"`
	BalanceAsOf       *time.Time `json:"balance_as_of"`
}

type AccountsListResponse struct {
	Items []AccountResponse `json:"items"`
}

type AccountHandler struct {
	uc          *account.Service
	currentUser func(*http.Request) domain.UserID
}

func NewAccountHandler(uc *account.Service, currentUser func(*http.Request) domain.UserID) *AccountHandler {
	return &AccountHandler{uc: uc, currentUser: currentUser}
}

func (h *AccountHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/accounts", h.ListAccounts)
	mux.HandleFunc("GET /api/v1/accounts/{accountId}", h.GetAccount)
}

func (h *AccountHandler) ListAccounts(w http.ResponseWriter, r *http.Request) {
	includeArchived := false
	if raw := strings.TrimSpace(r.URL.Query().Get("include_archived")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "validation.invalid_include_archived", "Некорректное значение include_archived")
			return
		}
		includeArchived = parsed
	}

	summaries, err := h.uc.ListAccounts(r.Context(), h.currentUser(r))
	if err != nil {
		writeUsecaseError(w, r, err)
		return
	}

	items := make([]AccountResponse, 0, len(summaries))
	for _, s := range summaries {
		if !includeArchived && s.Status == domain.AccountClosed {
			continue
		}
		items = append(items, toAccountResponse(s))
	}

	writeJSON(w, http.StatusOK, AccountsListResponse{Items: items})
}

func (h *AccountHandler) GetAccount(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("accountId")
	if !isUUID(id) {
		writeUsecaseError(w, r, account.ErrAccountNotFound)
		return
	}

	summary, err := h.uc.GetAccount(r.Context(), h.currentUser(r), domain.AccountID(id))
	if err != nil {
		writeUsecaseError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toAccountResponse(summary))
}

func toAccountResponse(s account.AccountSummary) AccountResponse {
	resp := AccountResponse{
		ID:       string(s.ID),
		BankCode: string(s.BankCode),
		Number:   s.Number,
		Name:     s.Name,
		Type:     accountTypeNames[s.Type],
		Status:   accountStatusNames[s.Status],
		Currency: string(s.Currency),
	}
	if s.ConnectionID != "" {
		v := string(s.ConnectionID)
		resp.ConnectionID = &v
	}
	if s.ExternalAccountID != "" {
		v := s.ExternalAccountID
		resp.ExternalAccountID = &v
	}
	if s.Balance != nil {
		amt := s.Balance.Amount.String()
		asOf := s.Balance.AsOf.UTC()
		resp.Balance = &amt
		resp.BalanceAsOf = &asOf
	}
	return resp
}
