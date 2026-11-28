package banksync

import (
	"context"
	"errors"

	"github.com/2inxs/openbanking-service/internal/domain"
)

type Service struct {
	banks       BankRepository
	connections ConnectionRepository
	clients     map[domain.BankCode]BankClient
	ids         IDGenerator
}

func NewService(banks BankRepository, connections ConnectionRepository, clients map[domain.BankCode]BankClient, ids IDGenerator) *Service {
	return &Service{banks: banks, connections: connections, clients: clients, ids: ids}
}

// ConnectBank подключает банк пользователю или возвращает существующее подключение
// created = true, если подключение создано этим вызовом
func (s *Service) ConnectBank(ctx context.Context, user domain.UserID, code domain.BankCode) (domain.BankConnection, bool, error) {
	bankID, err := s.banks.GetByCode(ctx, code)
	if err != nil {
		return domain.BankConnection{}, false, err
	}
	client, ok := s.clients[code]
	if !ok {
		return domain.BankConnection{}, false, ErrBankNotFound
	}
	existing, err := s.connections.GetByBank(ctx, user, bankID)
	if err == nil {
		return s.reconnect(ctx, user, existing, client)
	}
	if !errors.Is(err, ErrConnectionNotFound) {
		return domain.BankConnection{}, false, err
	}
	if _, err := client.Accounts(ctx); err != nil {
		return domain.BankConnection{}, false, err
	}
	id, err := s.ids.NewID()
	if err != nil {
		return domain.BankConnection{}, false, err
	}
	created, err := s.connections.Create(ctx, domain.BankConnection{
		ID: domain.BankConnectionID(id), UserID: user, BankID: bankID, Status: domain.ConnectionActive,
	})
	if errors.Is(err, ErrConnectionConflict) {
		winner, err := s.connections.GetByBank(ctx, user, bankID)
		return winner, false, err
	}
	if err != nil {
		return domain.BankConnection{}, false, err
	}
	return created, true, nil
}

// GetUserConnection возвращает подключение пользователя из БД
func (s *Service) GetUserConnection(ctx context.Context, user domain.UserID, id domain.BankConnectionID) (domain.BankConnection, error) {
	return s.connections.Get(ctx, user, id)
}

// reconnect возвращает существующее подключение.
// Если оно в статусе error или disconnected сначала заново проверяет доступ к банку и переводит подключение в active.
func (s *Service) reconnect(ctx context.Context, user domain.UserID, existing domain.BankConnection, client BankClient) (domain.BankConnection, bool, error) {
	if existing.Status == domain.ConnectionActive || !CanTransition(existing.Status, domain.ConnectionActive) {
		return existing, false, nil
	}
	if _, err := client.Accounts(ctx); err != nil {
		return domain.BankConnection{}, false, err
	}
	updated, err := s.connections.UpdateSyncState(ctx, user, existing.ID, existing.Version,
		ConnectionSyncState{Status: domain.ConnectionActive})
	if errors.Is(err, ErrConnectionConflict) {
		current, err := s.connections.Get(ctx, user, existing.ID)
		return current, false, err
	}
	if err != nil {
		return domain.BankConnection{}, false, err
	}
	return updated, false, nil
}
