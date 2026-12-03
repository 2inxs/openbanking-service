package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/2inxs/openbanking-service/internal/config"
	httpdelivery "github.com/2inxs/openbanking-service/internal/delivery/http"
	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/infrastructure/cache"
	"github.com/2inxs/openbanking-service/internal/infrastructure/cbr"
	"github.com/2inxs/openbanking-service/internal/infrastructure/identifier"
	"github.com/2inxs/openbanking-service/internal/infrastructure/openbanking"
	"github.com/2inxs/openbanking-service/internal/infrastructure/postgres"
	statementinfra "github.com/2inxs/openbanking-service/internal/infrastructure/statement"
	"github.com/2inxs/openbanking-service/internal/usecase/account"
	"github.com/2inxs/openbanking-service/internal/usecase/analytics"
	"github.com/2inxs/openbanking-service/internal/usecase/banksync"
	"github.com/2inxs/openbanking-service/internal/usecase/currency"
	"github.com/2inxs/openbanking-service/internal/usecase/statement"
	"github.com/2inxs/openbanking-service/internal/usecase/transaction"
	"github.com/2inxs/openbanking-service/pkg/logger"
)

// Run assembles dependencies. HTTP starts only after PostgreSQL is reachable.
func Run(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	if ctx.Err() != nil {
		return nil
	}

	demoUser := domain.UserID(strings.TrimSpace(cfg.DemoUserID))

	pool, err := postgres.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()

	rateCache := cache.NewRateCache()
	cbrClient := cbr.NewClient()
	rateRepo := postgres.NewRateRepository(pool)

	currencySvc := currency.NewService(cbrClient, rateRepo).WithCache(rateCache)
	currencySvc.WithRefreshCoordinator(postgres.NewRateRefreshCoordinator(pool), cfg.Rates.RefreshInterval, cfg.Rates.RetryInterval, cfg.Rates.RequestTimeout+cfg.Database.StatementTimeout+5*time.Second)
	refresher := currency.NewRefresher(currencySvc, currency.RefresherConfig{
		RefreshInterval: cfg.Rates.RefreshInterval,
		RetryInterval:   cfg.Rates.RetryInterval,
		RequestTimeout:  cfg.Rates.RequestTimeout,
	}, log)

	mockBankClient, err := openbanking.NewClient(cfg.MockBank.BaseURL, string(cfg.MockBank.Token))
	if err != nil {
		return fmt.Errorf("mock bank client: %w", err)
	}
	northBankClient, err := openbanking.NewClient(cfg.NorthBank.BaseURL, string(cfg.NorthBank.Token))
	if err != nil {
		return fmt.Errorf("north bank client: %w", err)
	}
	bankSvc := banksync.NewService(
		postgres.NewBankRepository(pool),
		postgres.NewConnectionRepository(pool),
		map[domain.BankCode]banksync.BankClient{
			"mockbank":  mockBankClient,
			"northbank": northBankClient,
		},
		identifier.UUIDGenerator{},
	).WithSync(postgres.NewBankSyncUnitOfWork(pool), time.Now)

	accountRepo := postgres.NewAccountRepository(pool)
	transactionRepo := postgres.NewTransactionRepository(pool)
	bankSvc.WithPendingReader(transactionRepo)

	accountSvc := account.NewService(accountRepo)
	statementSvc := statement.NewImportService(statementinfra.NewCSVParser(), statementinfra.NewXLSXParser(),
		postgres.NewStatementImportRepository(pool)).WithLogger(log)
	transactionSvc := transaction.NewService(accountRepo, transactionRepo)
	analyticsSvc := analytics.NewService(accountRepo, transactionRepo, currencySvc)

	currentUser := func(r *http.Request) domain.UserID {
		_ = logger.SetRequestUserID(r.Context(), string(demoUser))
		return demoUser
	}

	healthHandler := httpdelivery.NewHealthHandler(pool)
	accountHandler := httpdelivery.NewAccountHandler(accountSvc, currentUser)
	statementHandler := httpdelivery.NewStatementHandler(statementSvc, currentUser)
	var cursorSecret []byte
	if string(cfg.CursorSigningSecret) != "" {
		cursorSecret = []byte(string(cfg.CursorSigningSecret))
	} else {
		cursorSecret = make([]byte, 32)
		if _, err := rand.Read(cursorSecret); err != nil {
			return fmt.Errorf("generate cursor signing secret: %w", err)
		}
		log.Warn("CURSOR_SIGNING_SECRET is not set; using ephemeral in-memory key (set CURSOR_SIGNING_SECRET >= 32 bytes for multi-instance or persistent pagination)")
	}
	transactionHandler, err := httpdelivery.NewTransactionHandler(transactionSvc, currentUser, cursorSecret)
	if err != nil {
		return fmt.Errorf("transaction handler: %w", err)
	}
	analyticsHandler := httpdelivery.NewAnalyticsHandler(analyticsSvc, currentUser)
	connectionHandler := httpdelivery.NewBankConnectionHandler(bankSvc, currentUser)
	syncHandler := httpdelivery.NewBankSyncHandler(bankSvc, currentUser)
	rateHandler := httpdelivery.NewRateHandler(currencySvc)

	application := New(cfg, log,
		healthHandler.RegisterRoutes,
		accountHandler.RegisterRoutes,
		statementHandler.RegisterRoutes,
		transactionHandler.RegisterRoutes,
		analyticsHandler.RegisterRoutes,
		connectionHandler.RegisterRoutes,
		rateHandler.RegisterRoutes,
		syncHandler.RegisterRoutes,
	)
	application.AddWorker(refresher.Run)
	return application.Run(ctx)
}
