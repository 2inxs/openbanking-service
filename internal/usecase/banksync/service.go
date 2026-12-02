package banksync

import (
	"context"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
)

// Service выполняет сценарии банковского подключения и синхронизации
type Service struct {
	banks       BankRepository
	connections ConnectionRepository
	clients     map[domain.BankCode]BankClient
	ids         IDGenerator
	runner      TransactionRunner
	now         func() time.Time
	pending     PendingReader
}

type PendingReader interface {
	PendingBatch(context.Context, domain.UserID, domain.BankConnectionID, time.Time, int64, int) (PendingBatch, error)
}

type PendingTransaction struct {
	AccountID             domain.AccountID
	ExternalAccountID     string
	ExternalTransactionID string
	Since                 time.Time
}

type PendingBatch struct {
	Items    []PendingTransaction
	Deferred bool
	Cycle    int64
}

func (s *Service) WithPendingReader(reader PendingReader) *Service {
	s.pending = reader
	return s
}

// NewService создаёт сервис подключения банка. Для синхронизации вызовите WithSync
func NewService(banks BankRepository, connections ConnectionRepository, clients map[domain.BankCode]BankClient, ids IDGenerator) *Service {
	return &Service{banks: banks, connections: connections, clients: clients, ids: ids}
}

func (s *Service) WithSync(runner TransactionRunner, now func() time.Time) *Service {
	s.runner = runner
	s.now = now
	return s
}

type IDGenerator interface {
	NewID() (string, error)
}
