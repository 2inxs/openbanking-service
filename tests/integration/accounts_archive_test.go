//go:build integration

package integration_test

import (
"context"
"testing"

"github.com/2inxs/openbanking-service/internal/domain"
"github.com/2inxs/openbanking-service/internal/domain/money"
"github.com/2inxs/openbanking-service/internal/infrastructure/postgres"
)

func TestAccountIsArchivedPersistence(t *testing.T) {
ctx := context.Background()
pool, err := postgres.Open(ctx, databaseConfig(t))
if err != nil {
t.Fatalf("open db: %v", err)
}
defer pool.Close()

userID := domain.UserID("00000000-0000-4000-8000-000000000901")
bankID := domain.BankID("00000000-0000-4000-8000-000000000902")
accID := domain.AccountID("00000000-0000-4000-8000-000000000903")

_, _ = pool.Exec(ctx, `DELETE FROM accounts WHERE id = $1`, string(accID))
_, _ = pool.Exec(ctx, `INSERT INTO users (id, display_name) VALUES ($1, 'Archive Test') ON CONFLICT (id) DO NOTHING`, string(userID))
_, _ = pool.Exec(ctx, `INSERT INTO banks (id, code, name, base_url) VALUES ($1, 'archbank', 'Archive Bank', 'http://localhost') ON CONFLICT (id) DO NOTHING`, string(bankID))

repo := postgres.NewAccountRepository(pool)
created, err := repo.Create(ctx, domain.Account{
ID:         accID,
UserID:     userID,
BankID:     bankID,
Number:     "40817810000000000903",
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