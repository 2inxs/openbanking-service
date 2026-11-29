//go:build integration

package integration_test

import (
	"context"
	"testing"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/domain/money"
	"github.com/2inxs/openbanking-service/internal/infrastructure/identifier"
	"github.com/2inxs/openbanking-service/internal/infrastructure/postgres"
)

func mustNewID(t *testing.T, gen identifier.UUIDGenerator) string {
	t.Helper()
	id, err := gen.NewID()
	if err != nil {
		t.Fatalf("new uuid: %v", err)
	}
	return id
}

func TestAccountIsArchivedPersistence(t *testing.T) {
	ctx := context.Background()
	pool, err := postgres.Open(ctx, databaseConfig(t))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer pool.Close()

	gen := identifier.UUIDGenerator{}
	userID := domain.UserID(mustNewID(t, gen))
	bankID := domain.BankID(mustNewID(t, gen))
	accID := domain.AccountID(mustNewID(t, gen))
	bankCode := "arch_" + string(bankID)[:8]

	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM accounts WHERE id = $1`, string(accID))
		_, _ = pool.Exec(context.Background(), `DELETE FROM banks WHERE id = $1`, string(bankID))
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, string(userID))
	})

	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, password_hash, display_name) VALUES ($1, $2, '$2a$10$testplaceholderhash', 'Archive Test')`, string(userID), "arch_"+string(userID)[:8]+"@example.test"); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO banks (id, code, name, base_url) VALUES ($1, $2, 'Archive Bank', 'http://localhost')`, string(bankID), bankCode); err != nil {
		t.Fatalf("insert bank: %v", err)
	}

	repo := postgres.NewAccountRepository(pool)
	created, err := repo.Create(ctx, domain.Account{
		ID:         accID,
		UserID:     userID,
		BankID:     bankID,
		Number:     "408178100000" + string(accID)[:8],
		Name:       "Архивный счёт",
		Type:       domain.AccountCurrent,
		Status:     domain.AccountActive,
		IsArchived: true,
		Currency:   money.RUB,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if !created.IsArchived {
		t.Fatalf("expected created.IsArchived=true, got false")
	}

	got, err := repo.Get(ctx, userID, accID)
	if err != nil || !got.IsArchived {
		t.Fatalf("Get failed or IsArchived=false: err=%v got=%+v", err, got)
	}
}
