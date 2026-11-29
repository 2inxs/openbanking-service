package app

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/2inxs/openbanking-service/internal/config"
	httpdelivery "github.com/2inxs/openbanking-service/internal/delivery/http"
	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/infrastructure/cache"
	"github.com/2inxs/openbanking-service/internal/infrastructure/cbr"
	"github.com/2inxs/openbanking-service/internal/infrastructure/postgres"
	"github.com/2inxs/openbanking-service/internal/usecase/account"
	"github.com/2inxs/openbanking-service/internal/usecase/currency"
	"github.com/2inxs/openbanking-service/internal/usecase/transaction"
)

const defaultDemoUserID = "00000000-0000-4000-8000-000000000100"

// Run assembles dependencies. HTTP starts only after PostgreSQL is reachable.
func Run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	if ctx.Err() != nil {
		return nil
	}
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
	}, logger)
	accountRepo := postgres.NewAccountRepository(pool)
	transactionRepo := postgres.NewTransactionRepository(pool)
	accountSvc := account.NewService(accountRepo)
	transactionSvc := transaction.NewService(accountRepo, transactionRepo)
	demoUser := domain.UserID(defaultDemoUserID)
	if envUser := strings.TrimSpace(os.Getenv("DEMO_USER_ID")); envUser != "" {
		demoUser = domain.UserID(envUser)
	}
	currentUser := func(*http.Request) domain.UserID { return demoUser }
	healthHandler := httpdelivery.NewHealthHandler(pool)
	accountHandler := httpdelivery.NewAccountHandler(accountSvc, currentUser)
	transactionHandler := httpdelivery.NewTransactionHandler(transactionSvc, currentUser)
	rateHandler := httpdelivery.NewRateHandler(currencySvc)
	application := New(cfg, logger,
		healthHandler.RegisterRoutes,
		accountHandler.RegisterRoutes,
		transactionHandler.RegisterRoutes,
		rateHandler.RegisterRoutes,
	)
	application.AddWorker(refresher.Run)
	return application.Run(ctx)
}
