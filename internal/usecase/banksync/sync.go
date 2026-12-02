package banksync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/usecase/transaction"
)

const (
	firstSyncWindow           = 366 * 24 * time.Hour
	transactionsLookback      = 7 * 24 * time.Hour
	SyncErrorBankUnauthorized = "bank_unauthorized"
	SyncErrorBankUnavailable  = "bank_unavailable"
	SyncErrorBankInvalidData  = "bank_invalid_data"
	SyncErrorFailed           = "sync_failed"
)

type fetchedAccount struct {
	account      BankAccount
	balance      domain.BalanceSnapshot
	transactions []BankTransaction
	rechecks     []BankTransaction
}

// prepareSync проверяет, что подключение можно синхронизировать, и выбирает клиента банка
func (s *Service) prepareSync(ctx context.Context, user domain.UserID, id domain.BankConnectionID) (domain.BankConnection, BankClient, error) {
	if s.runner == nil {
		return domain.BankConnection{}, nil, errors.New("banksync: sync is not configured, call WithSync")
	}
	conn, err := s.connections.Get(ctx, user, id)
	if err != nil {
		return domain.BankConnection{}, nil, err
	}
	if !canSync(conn.Status) {
		return domain.BankConnection{}, nil, ErrConnectionNotSyncable
	}
	client, ok := s.clients[conn.BankCode]
	if !ok {
		return domain.BankConnection{}, nil, ErrBankNotFound
	}
	return conn, client, nil
}

// knownAccounts возвращает внешние ID счетов банка, которые уже сохранены у пользователя
// Короткая транзакция только на чтение, до запросов к банку
func (s *Service) knownAccounts(ctx context.Context, user domain.UserID, bank domain.BankID) (map[string]bool, error) {
	known := make(map[string]bool)
	err := s.runner.Within(ctx, func(repos Repositories) error {
		existing, err := repos.Accounts.ListByUser(ctx, user)
		if err != nil {
			return err
		}
		for _, a := range existing {
			if a.BankID == bank && a.ExternalAccountID != "" {
				known[a.ExternalAccountID] = true
			}
		}
		return nil
	})
	return known, err
}

// fetchAccounts получает счета, остатки и операции из банка. Вызывается до открытия транзакции:
// если не получен хотя бы один ответ, синхронизация не выполняется целиком
func fetchAccounts(ctx context.Context, client BankClient, known map[string]bool, knownFrom, newFrom, to time.Time) ([]fetchedAccount, error) {
	accounts, err := client.Accounts(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(accounts))
	result := make([]fetchedAccount, 0, len(accounts))
	for _, acc := range accounts {
		if _, ok := seen[acc.ExternalID]; ok {
			return nil, fmt.Errorf("%w: duplicate account id", ErrBankInvalidData)
		}
		seen[acc.ExternalID] = struct{}{}
		balance, err := client.Balance(ctx, acc.ExternalID)
		if err != nil {
			return nil, err
		}
		if balance.Value.Currency != acc.Currency {
			return nil, fmt.Errorf("%w: balance currency does not match account", ErrBankInvalidData)
		}
		from := knownFrom
		if !known[acc.ExternalID] {
			from = newFrom
		}
		txs, err := client.Transactions(ctx, acc.ExternalID, from, to)
		if err != nil {
			return nil, err
		}
		for _, tx := range txs {
			if tx.Value.Currency != acc.Currency {
				return nil, fmt.Errorf("%w: transaction currency does not match account", ErrBankInvalidData)
			}
		}
		result = append(result, fetchedAccount{
			account:      acc,
			balance:      balance,
			transactions: txs,
		})
	}
	return result, nil
}

// findImportedAccount ищет у пользователя единственный счёт, созданный импортом,
// который можно безопасно привязать к счёту банка. double == true, если подходящих несколько
func findImportedAccount(existing []domain.Account, bank domain.BankID, acc BankAccount) (match domain.Account, found, double bool) {
	if acc.Number == "" {
		return domain.Account{}, false, false
	}
	count := 0
	for _, a := range existing {
		if a.BankID == bank && a.ConnectionID == "" && a.ExternalAccountID == "" &&
			a.Number == acc.Number && a.Currency == acc.Currency {
			match = a
			count++
		}
	}
	switch count {
	case 0:
		return domain.Account{}, false, false
	case 1:
		return match, true, false
	default:
		return domain.Account{}, false, true
	}
}

func toAccount(conn domain.BankConnection, f fetchedAccount, id domain.AccountID) domain.Account {
	return domain.Account{
		ID:                id,
		UserID:            conn.UserID,
		BankID:            conn.BankID,
		ConnectionID:      conn.ID,
		ExternalAccountID: f.account.ExternalID,
		Number:            f.account.Number,
		Name:              f.account.Name,
		Type:              f.account.Type,
		Status:            f.account.Status,
		Currency:          f.account.Currency,
		Balance:           &f.balance,
	}
}

func toTransactionRecord(accountID domain.AccountID, id domain.TransactionID, tx BankTransaction, key string) transaction.Record {
	return transaction.Record{
		Transaction: domain.Transaction{
			ID:                    id,
			AccountID:             accountID,
			ExternalTransactionID: tx.ExternalID,
			Source:                domain.SourceOpenBanking,
			Status:                tx.Status,
			Value:                 tx.Value,
			BookedAt:              tx.BookedAt,
			ValueAt:               tx.ValueAt,
			Description:           tx.Description,
			MerchantName:          tx.MerchantName,
			MCC:                   tx.MCC,
		},
		OccurredAt:       occurredAt(tx),
		DeduplicationKey: key,
		RawBankStatus:    tx.RawStatus,
	}
}

// occurredAt момент операции для сортировки и фильтра по периоду:
// дата проведения, а для ожидающей операции без неё дата валютирования
func occurredAt(tx BankTransaction) time.Time {
	if tx.BookedAt != nil {
		return tx.BookedAt.UTC()
	}
	return tx.ValueAt.UTC()
}

type SyncResult struct {
	ConnectionID             domain.BankConnectionID
	AccountsSynced           int
	TransactionsImported     int
	TransactionsSkipped      int
	TransactionsUpdated      int
	TransactionsConflicted   int
	StatusConflicts          []StatusConflict
	PendingRecheckIncomplete bool
	SyncedAt                 time.Time
}

type StatusConflict struct {
	AccountID     domain.AccountID
	TransactionID domain.TransactionID
	StoredStatus  domain.TransactionStatusID
	BankStatus    domain.TransactionStatusID
}

func (s *Service) SyncConnection(ctx context.Context, user domain.UserID, id domain.BankConnectionID) (SyncResult, error) {
	conn, client, err := s.prepareSync(ctx, user, id)
	if err != nil {
		return SyncResult{}, err
	}
	now := s.now().UTC()
	to := now
	from := now.Add(-firstSyncWindow)
	if conn.LastSyncedAt != nil {
		from = conn.LastSyncedAt.Add(-transactionsLookback)
	}
	if s.pending == nil {
		return SyncResult{}, errors.New("banksync: pending reader is not configured")
	}
	known, err := s.knownAccounts(ctx, user, conn.BankID)
	if err != nil {
		return SyncResult{}, err
	}
	fetched, err := fetchAccounts(ctx, client, known, from, now.Add(-firstSyncWindow), to)
	if err != nil {
		s.markSyncFailed(ctx, user, conn, err)
		return SyncResult{}, err
	}
	batch, err := s.pending.PendingBatch(ctx, user, conn.ID, from, conn.Version, pendingBatchSize)
	if err != nil {
		return SyncResult{}, err
	}
	incomplete := s.reconcilePending(ctx, client, fetched, batch, from)
	accounts := make([]domain.Account, 0, len(fetched))
	for _, f := range fetched {
		accountID, err := s.ids.NewID()
		if err != nil {
			return SyncResult{}, err
		}
		accounts = append(accounts, toAccount(conn, f, domain.AccountID(accountID)))
	}
	var imported, skipped, updated, conflicted int
	var conflicts []StatusConflict
	err = s.runner.Within(ctx, func(repos Repositories) error {
		imported, skipped, updated, conflicted = 0, 0, 0, 0
		conflicts = nil
		if _, err := repos.Connections.UpdateSyncState(ctx, user, conn.ID, conn.Version,
			ConnectionSyncState{Status: domain.ConnectionActive, LastSyncedAt: &now}); err != nil {
			if errors.Is(err, ErrConnectionConflict) {
				return ErrSyncInProgress
			}
			return err
		}
		existing, err := repos.Accounts.ListByUser(ctx, user)
		if err != nil {
			return err
		}
		for i, a := range accounts {
			if !isKnownExternal(existing, conn.BankID, a.ExternalAccountID) {
				match, found, double := findImportedAccount(existing, conn.BankID, fetched[i].account)
				if found {
					if _, err := repos.Accounts.BindExternal(ctx, user, match.ID, conn.ID, a.ExternalAccountID); err != nil {
						return err
					}
					markBound(existing, match.ID, conn.ID, a.ExternalAccountID)
				}
				if double {
					slog.WarnContext(ctx, "imported account match is double, creating a new one",
						"connection_id", conn.ID)
				}
			}
			saved, err := repos.Accounts.UpsertExternal(ctx, a)
			if err != nil {
				return err
			}
			mainCount := len(fetched[i].transactions)
			candidates := slices.Concat(fetched[i].transactions, fetched[i].rechecks)
			for txIndex, tx := range candidates {
				key, _, err := TransactionDeduplicationKey(saved.ID, tx)
				if errors.Is(err, domain.ErrInsufficientDeduplicationData) {
					skipped++
					continue
				}
				if err != nil {
					return err
				}

				previous, err := repos.Transactions.GetByDeduplicationKey(ctx, user, saved.ID, key)
				if err == nil {
					if tx.Status == domain.TransactionPending && previous.Transaction.Status != domain.TransactionPending {
						skipped++
						continue
					}
					if !domain.CanUpdateTransactionStatus(previous.Transaction.Status, tx.Status) {
						conflicted++
						if len(conflicts) < 100 {
							conflicts = append(conflicts, StatusConflict{saved.ID, previous.Transaction.ID, previous.Transaction.Status, tx.Status})
						}
						slog.WarnContext(ctx, "transaction status conflict", "account_id", saved.ID, "transaction_id", previous.Transaction.ID,
							"stored_status", previous.Transaction.Status, "bank_status", tx.Status)
						continue
					}
					if sameBankFields(previous, tx) {
						skipped++
						continue
					}
					incoming := toTransactionRecord(saved.ID, previous.Transaction.ID, tx, key)
					if _, err := repos.Transactions.UpdateFromBank(ctx, user, incoming); err != nil {
						return err
					}
					updated++
					continue
				}
				if !errors.Is(err, transaction.ErrNotFound) {
					return err
				}
				if txIndex >= mainCount {
					skipped++
					continue
				}

				txID, err := s.ids.NewID()
				if err != nil {
					return err
				}
				if _, err := repos.Transactions.Create(ctx, user,
					toTransactionRecord(saved.ID, domain.TransactionID(txID), tx, key)); err != nil {
					return err
				}
				imported++
			}
		}
		return nil
	})
	if err != nil {
		if !errors.Is(err, ErrSyncInProgress) {
			s.markSyncFailed(ctx, user, conn, err)
		}
		return SyncResult{}, fmt.Errorf("sync connection %s: %w", conn.ID, err)
	}
	return SyncResult{
		ConnectionID:             conn.ID,
		AccountsSynced:           len(accounts),
		TransactionsImported:     imported,
		TransactionsSkipped:      skipped,
		TransactionsUpdated:      updated,
		TransactionsConflicted:   conflicted,
		StatusConflicts:          conflicts,
		PendingRecheckIncomplete: incomplete,
		SyncedAt:                 now,
	}, nil
}

func sameBankFields(saved transaction.Record, incoming BankTransaction) bool {
	old := saved.Transaction
	sameDate := func(old, incoming *time.Time) bool {
		return incoming == nil || (old != nil && old.Equal(*incoming))
	}
	return old.Status == incoming.Status && saved.RawBankStatus == incoming.RawStatus &&
		old.Value.Currency == incoming.Value.Currency && old.Value.Amount.Cmp(incoming.Value.Amount) == 0 &&
		sameDate(old.BookedAt, incoming.BookedAt) && sameDate(old.ValueAt, incoming.ValueAt) &&
		old.Description == incoming.Description && old.MerchantName == incoming.MerchantName && old.MCC == incoming.MCC
}

// isKnownExternal сообщает, есть ли уже счёт с этим внешним ID банка
func isKnownExternal(existing []domain.Account, bank domain.BankID, external string) bool {
	for _, e := range existing {
		if e.BankID == bank && e.ExternalAccountID == external {
			return true
		}
	}
	return false
}

// markBound помечает счёт в списке как привязанный, чтобы он больше не считался кандидатом
func markBound(existing []domain.Account, id domain.AccountID, conn domain.BankConnectionID, external string) {
	for j := range existing {
		if existing[j].ID == id {
			existing[j].ConnectionID = conn
			existing[j].ExternalAccountID = external
			return
		}
	}
}

// syncErrorCode возвращает безопасный код для last_sync_error: без текста ответа банка и реквизитов
func syncErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrBankUnauthorized):
		return SyncErrorBankUnauthorized
	case errors.Is(err, ErrBankUnavailable):
		return SyncErrorBankUnavailable
	case errors.Is(err, ErrBankInvalidData):
		return SyncErrorBankInvalidData
	default:
		return SyncErrorFailed
	}
}

// markSyncFailed помечает подключение как error после неудачной синхронизации
// Время последней успешной синхронизации сохраняется.
// Ошибка самой пометки только пишется в лог и не заменяет исходную ошибку
func (s *Service) markSyncFailed(ctx context.Context, user domain.UserID, conn domain.BankConnection, reason error) {
	if !canTransition(conn.Status, domain.ConnectionError) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	code := syncErrorCode(reason)

	_, err := s.connections.UpdateSyncState(ctx, user, conn.ID, conn.Version, ConnectionSyncState{
		Status:        domain.ConnectionError,
		LastSyncError: code,
	})
	if err != nil && !errors.Is(err, ErrConnectionConflict) {
		slog.WarnContext(ctx, "mark sync failed", "connection_id", conn.ID, "sync_error", code, "err", err)
	}
}
