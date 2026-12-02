package banksync

import (
	"context"
	"time"
)

const (
	pendingBatchSize   = 5
	pendingWindowSize  = 7 * 24 * time.Hour
	pendingBudget      = 2 * time.Second
	persistenceReserve = 3 * time.Second
)

func pendingWindow(item PendingTransaction, cutoff time.Time, cycle int64, batchSize int) (time.Time, time.Time) {
	origin := item.Since.UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour)
	span := cutoff.Sub(origin)
	if span <= 0 {
		return cutoff, cutoff
	}
	windows := int64((span-1)/pendingWindowSize) + 1
	from := origin.Add(time.Duration(pendingWindowIndex(cycle, batchSize, windows)) * pendingWindowSize)
	to := from.Add(pendingWindowSize)
	if to.After(cutoff) {
		to = cutoff
	}
	return from, to
}

func pendingWindowIndex(cycle int64, batchSize int, windows int64) int64 {
	width := int64(batchSize)
	stride := width
	gcd := func(a, b int64) int64 {
		for b != 0 {
			a, b = b, a%b
		}
		return a
	}
	// Each item must visit every window even if only the first HTTP request fits the budget.
	for gcd(stride, windows) != 1 {
		stride++
	}
	return ((cycle/width)%windows*stride + cycle%width) % windows
}

func (s *Service) reconcilePending(ctx context.Context, client BankClient, accounts []fetchedAccount, batch PendingBatch, cutoff time.Time) bool {
	incomplete := batch.Deferred
	budget := pendingBudget
	if deadline, ok := ctx.Deadline(); ok {
		available := time.Until(deadline) - persistenceReserve
		if available < budget {
			budget = available
		}
	}
	if budget <= 0 {
		return incomplete || len(batch.Items) > 0
	}
	recheckCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	type lookup struct {
		account  string
		from, to time.Time
	}
	type response struct {
		transactions []BankTransaction
		err          error
	}
	responses := make(map[lookup]response)
	byExternal := make(map[string]int, len(accounts))
	seen := make(map[string]map[string]bool, len(accounts))
	for i, account := range accounts {
		external := account.account.ExternalID
		byExternal[external] = i
		seen[external] = make(map[string]bool)
		for _, tx := range account.transactions {
			seen[external][tx.ExternalID] = true
		}
	}
	for offset := 0; offset < len(batch.Items); offset++ {
		item := batch.Items[(int(batch.Cycle%int64(len(batch.Items)))+offset)%len(batch.Items)]
		index, ok := byExternal[item.ExternalAccountID]
		if !ok {
			incomplete = true
			continue
		}
		if seen[item.ExternalAccountID][item.ExternalTransactionID] {
			continue
		}
		from, to := pendingWindow(item, cutoff, batch.Cycle, len(batch.Items))
		if recheckCtx.Err() != nil {
			incomplete = true
			break
		}
		key := lookup{item.ExternalAccountID, from, to}
		answer, loaded := responses[key]
		if !loaded {
			answer.transactions, answer.err = client.Transactions(recheckCtx, item.ExternalAccountID, from, to)
			responses[key] = answer
		}
		if answer.err != nil {
			incomplete = true
			continue
		}
		for _, tx := range answer.transactions {
			if tx.ExternalID != item.ExternalTransactionID {
				continue
			}
			if tx.Value.Currency != accounts[index].account.Currency {
				incomplete = true
				break
			}
			accounts[index].rechecks = append(accounts[index].rechecks, tx)
			seen[item.ExternalAccountID][tx.ExternalID] = true
			break
		}
	}
	return incomplete
}
