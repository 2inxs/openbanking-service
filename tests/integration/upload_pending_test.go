//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	httpdelivery "github.com/2inxs/openbanking-service/internal/delivery/http"
	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/domain/money"
	"github.com/2inxs/openbanking-service/internal/infrastructure/postgres"
	stmtinfra "github.com/2inxs/openbanking-service/internal/infrastructure/statement"
	"github.com/2inxs/openbanking-service/internal/usecase/analytics"
	"github.com/2inxs/openbanking-service/internal/usecase/banksync"
	"github.com/2inxs/openbanking-service/internal/usecase/currency"
	"github.com/2inxs/openbanking-service/internal/usecase/statement"
	"github.com/2inxs/openbanking-service/internal/usecase/transaction"
	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/charmap"
)

func TestStatementHTTPUpload(t *testing.T) {
	pool, owner, other, account := isolatedStatementImportPool(t)
	svc := statement.NewImportService(stmtinfra.NewCSVParser(), stmtinfra.NewXLSXParser(), postgres.NewStatementImportRepository(pool))
	mux := http.NewServeMux()
	httpdelivery.NewStatementHandler(svc, func(r *http.Request) domain.UserID {
		if r.Header.Get("X-Test-Other") == "true" {
			return other
		}
		return owner
	}).RegisterRoutes(mux)
	server := httptest.NewServer(mux)
	defer server.Close()
	post := func(name, encoding string, raw []byte, foreign bool) (int, []byte) {
		t.Helper()
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		if err := w.WriteField("account_id", string(account)); err != nil {
			t.Fatal(err)
		}
		if err := w.WriteField("encoding", encoding); err != nil {
			t.Fatal(err)
		}
		part, err := w.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(raw); err != nil {
			t.Fatal(err)
		}
		if err = w.Close(); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest("POST", server.URL+"/api/v1/statements/import", &buf)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", w.FormDataContentType())
		if foreign {
			req.Header.Set("X-Test-Other", "true")
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, body
	}
	const header = "account_number;booked_at;amount;currency;external_id;description;counterparty\n"
	csv := []byte(header + "40817810000000000001;2026-11-20;-100.00;RUB;csv-1;Оплата;Магазин\n")
	for _, foreign := range []bool{true, false, false} {
		status, body := post("test.csv", "utf-8", csv, foreign)
		if foreign {
			if status != 404 {
				t.Fatalf("foreign: %d %s", status, body)
			}
			continue
		}
		if status != 200 {
			t.Fatalf("csv: %d %s", status, body)
		}
		var report httpdelivery.ImportReportResponse
		if err := json.Unmarshal(body, &report); err != nil {
			t.Fatal(err)
		}
		if report.ImportID == "" || report.Status != "completed" || report.ImportedCount+report.SkippedCount != 1 {
			t.Fatalf("report=%+v", report)
		}
	}
	cp, err := charmap.Windows1251.NewEncoder().Bytes([]byte(strings.Replace(string(csv), "csv-1", "cp-1", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if status, body := post("test.csv", "windows-1251", cp, false); status != 200 {
		t.Fatalf("cp1251: %d %s", status, body)
	}
	xlsx := excelize.NewFile()
	defer xlsx.Close()
	for i, row := range [][]interface{}{{"account_number", "booked_at", "amount", "currency", "external_id", "description", "counterparty"},
		{"40817810000000000001", "2026-11-20", "-200.00", "RUB", "xlsx-1", "Оплата", "Магазин"}} {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := xlsx.SetSheetRow("Sheet1", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	xlsxRaw, err := xlsx.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if status, body := post("test.xlsx", "utf-8", xlsxRaw.Bytes(), false); status != 200 {
		t.Fatalf("xlsx: %d %s", status, body)
	}
	for _, bad := range []string{
		header + "40817810000000000001;2026-11-20;-100.00;RUB;tail-good;Оплата;Магазин\n40817810000000000001;bad-date;-10.00;RUB;tail-bad;Оплата;Магазин\n",
		strings.Replace(string(csv), "40817810000000000001", "40817810000000009999", 1),
		strings.Replace(string(csv), "RUB", "USD", 1),
	} {
		if status, body := post("bad.csv", "utf-8", []byte(bad), false); status != 400 {
			t.Fatalf("bad file: %d %s", status, body)
		}
	}
	var count int
	if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM transactions").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("duplicates/partial import: count=%d", count)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = svc.Import(ctx, statement.ImportCommand{UserID: owner, AccountID: account, FileName: "cancel.csv", Reader: bytes.NewReader(csv)})
	if err == nil {
		t.Fatal("canceled import succeeded")
	}
}

func TestPendingBatchRotationAndOwnership(t *testing.T) {
	ctx := context.Background()
	pool, owner, other, account := isolatedStatementImportPool(t)
	repo := postgres.NewTransactionRepository(pool)
	date := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	amount, err := money.Parse("-1.00")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		external := fmt.Sprintf("old-%02d", i)
		key, _, err := domain.ComputeTransactionDeduplicationKey(domain.DeduplicationInput{AccountID: account, Source: domain.SourceOpenBanking, ExternalID: external, Amount: amount, Currency: money.RUB, ValueAt: &date})
		if err != nil {
			t.Fatal(err)
		}
		_, err = repo.Create(ctx, owner, transaction.Record{Transaction: domain.Transaction{ID: domain.TransactionID(newID(t)), AccountID: account, Source: domain.SourceOpenBanking, Status: domain.TransactionPending,
			ExternalTransactionID: external, Value: money.Money{Amount: amount, Currency: money.RUB}, ValueAt: &date}, OccurredAt: date, DeduplicationKey: key})
		if err != nil {
			t.Fatal(err)
		}
	}
	var connection domain.BankConnectionID
	if err := pool.QueryRow(ctx, "SELECT bank_connection_id::text FROM accounts WHERE id=$1", string(account)).Scan(&connection); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for version := int64(0); version < 3; version++ {
		batch, err := repo.PendingBatch(ctx, owner, connection, date.Add(24*time.Hour), version, 5)
		if err != nil {
			t.Fatal(err)
		}
		if !batch.Deferred || len(batch.Items) > 5 {
			t.Fatalf("batch=%+v", batch)
		}
		for _, item := range batch.Items {
			if seen[item.ExternalTransactionID] {
				t.Fatal("same page repeated")
			}
			seen[item.ExternalTransactionID] = true
		}
	}
	if len(seen) != 12 {
		t.Fatalf("pending starved: %d", len(seen))
	}
	if batch, err := repo.PendingBatch(ctx, other, connection, date.Add(24*time.Hour), 0, 5); err != nil || len(batch.Items) != 0 {
		t.Fatalf("ownership: %+v %v", batch, err)
	}
}

func TestBankTransactionUpdatePreservesIdentityAndOwnership(t *testing.T) {
	ctx := context.Background()
	pool, owner, other, account := isolatedStatementImportPool(t)
	var schema string
	if err := pool.QueryRow(ctx, "SELECT current_schema()").Scan(&schema); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "CREATE TRIGGER guard_transaction_identity BEFORE UPDATE ON "+pgx.Identifier{schema, "transactions"}.Sanitize()+" FOR EACH ROW EXECUTE FUNCTION public.guard_transaction_identity()"); err != nil {
		t.Fatal(err)
	}
	amount, err := money.Parse("-100.00")
	if err != nil {
		t.Fatal(err)
	}
	oldDate := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	key, _, err := domain.ComputeTransactionDeduplicationKey(domain.DeduplicationInput{AccountID: account, Source: domain.SourceOpenBanking, ExternalID: "bank-1", Amount: amount, Currency: money.RUB, ValueAt: &oldDate})
	if err != nil {
		t.Fatal(err)
	}
	repo := postgres.NewTransactionRepository(pool)
	before, err := repo.Create(ctx, owner, transaction.Record{Transaction: domain.Transaction{ID: domain.TransactionID(newID(t)), AccountID: account, Source: domain.SourceOpenBanking,
		ExternalTransactionID: "bank-1", Status: domain.TransactionPending, Value: money.Money{Amount: amount, Currency: money.RUB}, ValueAt: &oldDate}, OccurredAt: oldDate, DeduplicationKey: key, RawBankStatus: "Pending"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE transactions SET category_id=1,is_category_manual=true WHERE id=$1", string(before.Transaction.ID)); err != nil {
		t.Fatal(err)
	}
	var connection domain.BankConnectionID
	if err := pool.QueryRow(ctx, "SELECT bank_connection_id::text FROM accounts WHERE id=$1", string(account)).Scan(&connection); err != nil {
		t.Fatal(err)
	}
	batch, err := repo.PendingBatch(ctx, owner, connection, oldDate.Add(24*time.Hour), 0, 5)
	if err != nil || len(batch.Items) != 1 || !batch.Items[0].Since.Equal(oldDate) {
		t.Fatalf("batch=%+v err=%v", batch, err)
	}
	if batch, err := repo.PendingBatch(ctx, other, connection, oldDate.Add(24*time.Hour), 0, 5); err != nil || len(batch.Items) != 0 {
		t.Fatalf("foreign pending leaked: %v %v", batch, err)
	}
	incoming := before
	booked := oldDate.Add(30 * 24 * time.Hour)
	incoming.Transaction.Status = domain.TransactionBooked
	incoming.Transaction.BookedAt = &booked
	incoming.RawBankStatus = "Booked"
	incoming.OccurredAt = booked
	analyticsService := analytics.NewService(postgres.NewAccountRepository(pool), repo,
		currency.NewService(nil, postgres.NewRateRepository(pool)))
	checkExpense := func(want string) {
		t.Helper()
		result, err := analyticsService.Summary(ctx, analytics.SummaryQuery{UserID: owner, Currency: money.RUB,
			From: booked.Add(-time.Hour), To: booked.Add(time.Hour), AccountIDs: []domain.AccountID{account}})
		if err != nil {
			t.Fatal(err)
		}
		if result.TotalExpense.String() != want {
			t.Fatalf("expense=%s want=%s", result.TotalExpense.String(), want)
		}
	}
	checkExpense("0.0000")
	rollback := errors.New("rollback update")
	if err := postgres.NewBankSyncUnitOfWork(pool).Within(ctx, func(repos banksync.Repositories) error {
		if _, err := repos.Transactions.UpdateFromBank(ctx, owner, incoming); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatalf("rollback: %v", err)
	}
	rolledBack, err := repo.GetByExternalID(ctx, owner, account, "bank-1")
	if err != nil || rolledBack.Transaction.Status != domain.TransactionPending {
		t.Fatalf("partial update: %+v %v", rolledBack, err)
	}
	if _, err := repo.UpdateFromBank(ctx, other, incoming); !errors.Is(err, transaction.ErrNotFound) {
		t.Fatalf("foreign update: %v", err)
	}
	got, err := repo.UpdateFromBank(ctx, owner, incoming)
	if err != nil {
		t.Fatal(err)
	}
	if got.Transaction.ID != before.Transaction.ID || !got.OccurredAt.Equal(oldDate) || got.Transaction.Status != domain.TransactionBooked || got.RawBankStatus != "Booked" {
		t.Fatalf("updated=%+v", got)
	}
	checkExpense("-100.0000")
	var category int
	var manual bool
	if err := pool.QueryRow(ctx, "SELECT category_id,is_category_manual FROM transactions WHERE id=$1", string(before.Transaction.ID)).Scan(&category, &manual); err != nil {
		t.Fatal(err)
	}
	if category != 1 || !manual {
		t.Fatal("manual category overwritten")
	}
	if _, err := repo.UpdateFromBank(ctx, owner, incoming); err != nil {
		t.Fatalf("repeat: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE transactions SET category_id=NULL,is_category_manual=true WHERE id=$1", string(before.Transaction.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UpdateFromBank(ctx, owner, incoming); err != nil {
		t.Fatal(err)
	}
	var cleared *int
	if err := pool.QueryRow(ctx, "SELECT category_id,is_category_manual FROM transactions WHERE id=$1", string(before.Transaction.ID)).Scan(&cleared, &manual); err != nil {
		t.Fatal(err)
	}
	if cleared != nil || !manual {
		t.Fatal("manual category clearing overwritten")
	}
	incoming.Transaction.Status = domain.TransactionPending
	if _, err := repo.UpdateFromBank(ctx, owner, incoming); !errors.Is(err, transaction.ErrNotFound) {
		t.Fatalf("terminal status downgraded: %v", err)
	}
	if batch, err := repo.PendingBatch(ctx, owner, connection, oldDate.Add(24*time.Hour), 0, 5); err != nil || len(batch.Items) != 0 {
		t.Fatalf("booked still pending: %v %v", batch, err)
	}
}
