package analytics

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/domain/money"
	"github.com/2inxs/openbanking-service/internal/usecase/currency"
	"github.com/2inxs/openbanking-service/internal/usecase/transaction"
)

var (
	ErrInvalidInput    = errors.New("analytics: invalid input")
	ErrInvalidCurrency = currency.ErrInvalidCurrency
	ErrRateNotFound    = currency.ErrRateNotFound
)

const (
	maxStrictIDLen = 128
	maxAccountIDs  = 50
	maxPeriod      = 366 * 24 * time.Hour
	txPageSize     = 200
)

type AccountReader interface {
	ListByUser(ctx context.Context, userID domain.UserID) ([]domain.Account, error)
}

type TransactionReader interface {
	// ListBooked filters From/To by booked_at; cursor ordering remains occurred_at, id.
	ListBooked(ctx context.Context, userID domain.UserID, filter transaction.Filter) (transaction.Page, error)
}

type Converter interface {
	Convert(ctx context.Context, req currency.ConvertRequest) (currency.ConvertResult, error)
}

type SummaryQuery struct {
	UserID     domain.UserID
	Currency   money.Currency
	From       time.Time // Включительно (>= From)
	To         time.Time // Исключительно (< To)
	AccountIDs []domain.AccountID
}

// AccountBalanceDetail фиксирует исходный остаток, его эквивалент в целевой валюте, дату остатка и дату курса.
type AccountBalanceDetail struct {
	AccountID       domain.AccountID
	OriginalBalance money.Money
	ConvertedAmount money.Money
	BalanceAsOf     time.Time
	RateDate        time.Time
}

type SummaryResult struct {
	Currency               money.Currency
	TotalBalance           money.Amount
	TotalIncome            money.Amount
	TotalExpense           money.Amount
	NetFlow                money.Amount
	AccountsIncluded       int
	AccountsWithoutBalance int
	AccountBalances        []AccountBalanceDetail
	RateDates              []time.Time
}

type Service struct {
	accounts  AccountReader
	txRepo    TransactionReader
	converter Converter
}

func NewService(accounts AccountReader, txRepo TransactionReader, converter Converter) *Service {
	return &Service{
		accounts:  accounts,
		txRepo:    txRepo,
		converter: converter,
	}
}

func validateStrictID(raw string) error {
	if raw == "" || len(raw) > maxStrictIDLen || raw != strings.TrimSpace(raw) {
		return ErrInvalidInput
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] <= 0x20 || raw[i] == 0x7f {
			return ErrInvalidInput
		}
	}
	return nil
}

type cachedPair struct {
	exactRate *big.Rat
	rateDate  time.Time
}

func (s *Service) Summary(ctx context.Context, q SummaryQuery) (SummaryResult, error) {
	if s == nil || s.accounts == nil || s.txRepo == nil || s.converter == nil {
		return SummaryResult{}, errors.New("analytics: service is not initialized")
	}
	if err := validateStrictID(string(q.UserID)); err != nil {
		return SummaryResult{}, err
	}
	if err := q.Currency.Validate(); err != nil {
		return SummaryResult{}, ErrInvalidCurrency
	}
	if q.From.IsZero() || q.To.IsZero() || !q.From.Before(q.To) {
		return SummaryResult{}, fmt.Errorf("%w: from must be strictly before to", ErrInvalidInput)
	}
	if q.To.Sub(q.From) > maxPeriod {
		return SummaryResult{}, fmt.Errorf("%w: period exceeds maximum allowed range", ErrInvalidInput)
	}
	if len(q.AccountIDs) > maxAccountIDs {
		return SummaryResult{}, fmt.Errorf("%w: too many account_ids", ErrInvalidInput)
	}

	requestedIDs := make(map[domain.AccountID]struct{}, len(q.AccountIDs))
	orderedRequested := make([]domain.AccountID, 0, len(q.AccountIDs))
	for _, id := range q.AccountIDs {
		if err := validateStrictID(string(id)); err != nil {
			return SummaryResult{}, fmt.Errorf("%w: invalid account_id", ErrInvalidInput)
		}
		if _, exists := requestedIDs[id]; !exists {
			requestedIDs[id] = struct{}{}
			orderedRequested = append(orderedRequested, id)
		}
	}

	allAccounts, err := s.accounts.ListByUser(ctx, q.UserID)
	if err != nil {
		return SummaryResult{}, err
	}

	byID := make(map[domain.AccountID]domain.Account, len(allAccounts))
	for _, acc := range allAccounts {
		if acc.UserID != q.UserID {
			continue
		}
		if err := acc.Validate(); err != nil {
			return SummaryResult{}, fmt.Errorf("%w: %v", domain.ErrInvalidModel, err)
		}
		byID[acc.ID] = acc
	}

	var selected []domain.Account
	if len(orderedRequested) > 0 {
		selected = make([]domain.Account, 0, len(orderedRequested))
		for _, id := range orderedRequested {
			acc, ok := byID[id]
			if !ok {
				return SummaryResult{}, fmt.Errorf("%w: account %s not found", ErrInvalidInput, id)
			}
			selected = append(selected, acc)
		}
	} else {
		selected = make([]domain.Account, 0, len(byID))
		for _, acc := range allAccounts {
			if acc.UserID == q.UserID && !acc.IsArchived {
				selected = append(selected, acc)
			}
		}
	}

	totalBalance := money.Amount{}
	totalIncome := money.Amount{}
	totalExpense := money.Amount{}
	accountsWithoutBalance := 0
	accountBalances := make([]AccountBalanceDetail, 0, len(selected))

	rateDatesSeen := make(map[time.Time]struct{})
	var rateDates []time.Time
	recordRateDate := func(d time.Time) {
		if d.IsZero() {
			return
		}
		u := d.UTC()
		if _, ok := rateDatesSeen[u]; !ok {
			rateDatesSeen[u] = struct{}{}
			rateDates = append(rateDates, u)
		}
	}

	// Локальный кеш курсов внутри одного запроса Summary, чтобы не пересчитывать одну дату многократно.
	pairCache := make(map[string]cachedPair)
	convertExact := func(val money.Money, date *time.Time) (money.Money, time.Time, error) {
		dateKey := "latest"
		if date != nil {
			dateKey = currency.RateCalendarDate(*date).Format("2006-01-02")
		}
		key := string(val.Currency) + "|" + string(q.Currency) + "|" + dateKey
		if cached, ok := pairCache[key]; ok && cached.exactRate != nil {
			ratAmt := new(big.Rat).Mul(val.Amount.Rat(), cached.exactRate)
			rounded, err := money.FromRat(ratAmt, money.Scale)
			if err != nil {
				return money.Money{}, time.Time{}, err
			}
			return money.Money{Amount: rounded, Currency: q.Currency}, cached.rateDate, nil
		}

		res, err := s.converter.Convert(ctx, currency.ConvertRequest{
			Amount: val,
			To:     q.Currency,
			Date:   date,
		})
		if err != nil {
			return money.Money{}, time.Time{}, mapConvertError(err)
		}
		if res.ExactRate != nil {
			pairCache[key] = cachedPair{
				exactRate: new(big.Rat).Set(res.ExactRate),
				rateDate:  res.RateDate.UTC(),
			}
		}
		return res.Target, res.RateDate.UTC(), nil
	}

	fromUTC := q.From.UTC()
	toUTC := q.To.UTC()

	for _, acc := range selected {
		if acc.Balance == nil {
			accountsWithoutBalance++
		} else {
			convertedBal, rateDate, err := convertExact(acc.Balance.Value, nil)
			if err != nil {
				return SummaryResult{}, err
			}
			totalBalance = totalBalance.Add(convertedBal.Amount)
			recordRateDate(rateDate)
			accountBalances = append(accountBalances, AccountBalanceDetail{
				AccountID:       acc.ID,
				OriginalBalance: acc.Balance.Value,
				ConvertedAmount: convertedBal,
				BalanceAsOf:     acc.Balance.AsOf.UTC(),
				RateDate:        rateDate,
			})
		}

		var after *transaction.Cursor
		for {
			page, err := s.txRepo.ListBooked(ctx, q.UserID, transaction.Filter{
				AccountID: acc.ID,
				From:      &fromUTC,
				To:        &toUTC,
				After:     after,
				Limit:     txPageSize,
			})
			if err != nil {
				return SummaryResult{}, err
			}

			for _, rec := range page.Items {
				if err := rec.Transaction.ValidateForAccount(acc); err != nil {
					return SummaryResult{}, fmt.Errorf("%w: %v", domain.ErrInvalidModel, err)
				}
				if rec.Transaction.Status != domain.TransactionBooked {
					continue
				}
				if rec.Transaction.Value.Amount.Sign() == 0 {
					continue
				}

				rateAt := rec.OccurredAt.UTC()
				if rec.Transaction.BookedAt != nil {
					rateAt = rec.Transaction.BookedAt.UTC()
				}

				convertedTx, rateDate, err := convertExact(rec.Transaction.Value, &rateAt)
				if err != nil {
					return SummaryResult{}, err
				}
				recordRateDate(rateDate)

				if rec.Transaction.Value.Amount.Sign() > 0 {
					totalIncome = totalIncome.Add(convertedTx.Amount)
				} else if rec.Transaction.Value.Amount.Sign() < 0 {
					totalExpense = totalExpense.Add(convertedTx.Amount)
				}
			}

			if page.Next == nil {
				break
			}
			after = page.Next
		}
	}

	netFlow := totalIncome.Add(totalExpense)

	return SummaryResult{
		Currency:               q.Currency,
		TotalBalance:           totalBalance,
		TotalIncome:            totalIncome,
		TotalExpense:           totalExpense,
		NetFlow:                netFlow,
		AccountsIncluded:       len(selected),
		AccountsWithoutBalance: accountsWithoutBalance,
		AccountBalances:        accountBalances,
		RateDates:              rateDates,
	}, nil
}

func mapConvertError(err error) error {
	switch {
	case errors.Is(err, currency.ErrRateNotFound):
		return ErrRateNotFound
	case errors.Is(err, currency.ErrInvalidCurrency):
		return ErrInvalidCurrency
	default:
		return err
	}
}
