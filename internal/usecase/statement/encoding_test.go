package statement_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/domain/money"
	infra "github.com/2inxs/openbanking-service/internal/infrastructure/statement"
	"github.com/2inxs/openbanking-service/internal/usecase/statement"
	"golang.org/x/text/encoding/charmap"
)

type encodingRepo struct{ hash, description string }

func (*encodingRepo) GetTargetAccount(context.Context, domain.UserID, domain.AccountID) (statement.ImportTargetAccount, error) {
	return statement.ImportTargetAccount{ID: "account", Currency: money.RUB}, nil
}
func (r *encodingRepo) ImportStream(_ context.Context, target statement.ImportTargetAccount, _ string, chunks <-chan statement.TransactionChunk, finalize func() (string, []statement.RowError, error)) (statement.ImportResult, error) {
	for chunk := range chunks {
		for _, row := range chunk.Rows {
			r.description = row.Description
		}
	}
	hash, _, err := finalize()
	r.hash = hash
	return statement.ImportResult{AccountID: target.ID}, err
}
func TestImportWindows1251PreservesRawFileHash(t *testing.T) {
	text := "account_number;booked_at;amount;currency;external_id;description;counterparty\n40817810000000000001;2026-11-20;-100.00;RUB;op-1;Оплата;Магазин\n"
	raw, err := charmap.Windows1251.NewEncoder().Bytes([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	repo := &encodingRepo{}
	svc := statement.NewImportService(infra.NewCSVParser(), infra.NewXLSXParser(), repo)
	_, err = svc.Import(context.Background(), statement.ImportCommand{UserID: "owner", AccountID: "account", FileName: "a.csv", Encoding: "windows-1251", Reader: bytes.NewReader(raw)})
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(raw)
	if repo.description != "Оплата" || repo.hash != hex.EncodeToString(hash[:]) {
		t.Fatalf("description=%s hash=%s", repo.description, repo.hash)
	}
	_, err = svc.Import(context.Background(), statement.ImportCommand{UserID: "owner", AccountID: "account", FileName: "a.csv", Reader: bytes.NewReader([]byte(text))})
	if err != nil {
		t.Fatalf("shared parser mutated by encoding override: %v", err)
	}
}
