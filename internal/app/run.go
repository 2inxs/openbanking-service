package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/2inxs/openbanking-service/internal/config"
	httpdelivery "github.com/2inxs/openbanking-service/internal/delivery/http"
	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/infrastructure/cache"
	"github.com/2inxs/openbanking-service/internal/infrastructure/cbr"
	"github.com/2inxs/openbanking-service/internal/infrastructure/identifier"
	"github.com/2inxs/openbanking-service/internal/infrastructure/openbanking"
	"github.com/2inxs/openbanking-service/internal/infrastructure/postgres"
	"github.com/2inxs/openbanking-service/internal/usecase/banksync"
	"github.com/2inxs/openbanking-service/internal/usecase/currency"
)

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

	mockBankClient, err := openbanking.NewClient(cfg.MockBank.BaseURL, string(cfg.MockBank.Token))
	if err != nil {
		return fmt.Errorf("mock bank client: %w", err)
	}
	bankSvc := banksync.NewService(
		postgres.NewBankRepository(pool),
		postgres.NewConnectionRepository(pool),
		map[domain.BankCode]banksync.BankClient{"mockbank": mockBankClient},
		identifier.UUIDGenerator{},
	).WithSync(postgres.NewBankSyncUnitOfWork(pool), time.Now)
	demoUser := domain.UserID(cfg.DemoUserID)

	connectionHandler := httpdelivery.NewBankConnectionHandler(bankSvc, func(*http.Request) domain.UserID { return demoUser })
	rateHandler := httpdelivery.NewRateHandler(currencySvc)
	syncHandler := httpdelivery.NewBankSyncHandler(bankSvc, currentUser)
	
	application := New(cfg, logger, connectionHandler.RegisterRoutes, rateHandler.RegisterRoutes)
	application.AddWorker(refresher.Run)
	return application.Run(ctx)
}
