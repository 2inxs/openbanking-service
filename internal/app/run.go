package app

import (
	"context"
	"fmt"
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
	"github.com/2inxs/openbanking-service/pkg/logger"
)

const defaultDemoUserID = "00000000-0000-4000-8000-000000000100"

func isValidUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return false
			}
		}
	}
	return true
}

// Run assembles dependencies. HTTP starts only after PostgreSQL is reachable.
func Run(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	if ctx.Err() != nil {
		return nil
	}

	rawDemoUser := defaultDemoUserID
	if envUser := strings.TrimSpace(os.Getenv("DEMO_USER_ID")); envUser != "" {
		rawDemoUser = envUser
	}
	if !isValidUUID(rawDemoUser) {
		return fmt.Errorf("invalid DEMO_USER_ID: expected UUID format")
	}
	demoUser := domain.UserID(rawDemoUser)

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

	accountRepo := postgres.NewAccountRepository(pool)
	transactionRepo := postgres.NewTransactionRepository(pool)

	accountSvc := account.NewService(accountRepo)
	transactionSvc := transaction.NewService(accountRepo, transactionRepo)

	currentUser := func(r *http.Request) domain.UserID {
		_ = logger.SetRequestUserID(r.Context(), string(demoUser))
		return demoUser
	}

	healthHandler := httpdelivery.NewHealthHandler(pool)
	accountHandler := httpdelivery.NewAccountHandler(accountSvc, currentUser)
	transactionHandler := httpdelivery.NewTransactionHandler(transactionSvc, currentUser)
	rateHandler := httpdelivery.NewRateHandler(currencySvc)

	application := New(cfg, log,
		healthHandler.RegisterRoutes,
		accountHandler.RegisterRoutes,
		transactionHandler.RegisterRoutes,
		rateHandler.RegisterRoutes,
	)
	application.AddWorker(refresher.Run)
	return application.Run(ctx)
}
