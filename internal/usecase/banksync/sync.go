package banksync

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
)

type fetchedAccount struct {
	account BankAccount
	balance domain.BalanceSnapshot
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

// fetchAccounts получает счета и остатки из банка. Вызывается до открытия транзакции:
// если не получен хотя бы один остаток, синхронизация не выполняется целиком
func fetchAccounts(ctx context.Context, client BankClient) ([]fetchedAccount, error) {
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
		result = append(result, fetchedAccount{account: acc, balance: balance})
	}
	return result, nil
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

type AccountsSyncResult struct {
	ConnectionID   domain.BankConnectionID
	AccountsSynced int
	SyncedAt       time.Time
}

func (s *Service) SyncAccounts(ctx context.Context, user domain.UserID, id domain.BankConnectionID) (AccountsSyncResult, error) {
	conn, client, err := s.prepareSync(ctx, user, id)
	if err != nil {
		return AccountsSyncResult{}, err
	}
	fetched, err := fetchAccounts(ctx, client)
	if err != nil {
		return AccountsSyncResult{}, err
	}
	accounts := make([]domain.Account, 0, len(fetched))
	for _, f := range fetched {
		accountID, err := s.ids.NewID()
		if err != nil {
			return AccountsSyncResult{}, err
		}
		accounts = append(accounts, toAccount(conn, f, domain.AccountID(accountID)))
	}
	now := s.now().UTC()
	err = s.runner.Within(ctx, func(repos Repositories) error {
		if _, err := repos.Connections.UpdateSyncState(ctx, user, conn.ID, conn.Version,
			ConnectionSyncState{Status: domain.ConnectionActive, LastSyncedAt: &now}); err != nil {
			if errors.Is(err, ErrConnectionConflict) {
				return ErrSyncInProgress
			}
			return err
		}
		for _, a := range accounts {
			if _, err := repos.Accounts.UpsertExternal(ctx, a); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return AccountsSyncResult{}, err
	}
	return AccountsSyncResult{ConnectionID: conn.ID, AccountsSynced: len(accounts), SyncedAt: now}, nil
}
