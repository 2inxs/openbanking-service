package statement

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/2inxs/openbanking-service/internal/domain/money"
)

const (
	MaxFileSize           = 10 << 20 // 10 МБ по умолчанию (переопределяется в парсере)
	MaxRows               = 100_000
	DefaultChunkSize      = 1000
	MaxCollectedRowErrors = 100
)

var (
	ErrEmptyStatement      = errors.New("statement: file has no transactions")
	ErrInvalidHeader       = errors.New("statement: invalid statement header")
	ErrFileTooLarge        = errors.New("statement: file size exceeds limit")
	ErrTooManyRows         = errors.New("statement: row limit exceeded")
	ErrMalformedFile       = errors.New("statement: malformed file structure")
	ErrValidationFailed    = errors.New("statement: one or more rows are invalid")
	ErrUnsupportedEncoding = errors.New("statement: unsupported encoding")
)

type RowError struct {
	Row     int
	Message string
}

func (e RowError) Error() string {
	return fmt.Sprintf("row %d: %s", e.Row, e.Message)
}

type TransactionRow struct {
	RowNumber        int
	ExternalID       string
	BookedAt         time.Time
	Value            money.Money
	Description      string
	CounterpartyName string
}

type TransactionChunk struct {
	AccountNumber string
	Currency      money.Currency
	Rows          []TransactionRow
}

type ParsedStatement struct {
	AccountNumber string
	Currency      money.Currency
	Transactions  []TransactionRow
	RowErrors     []RowError
}

type Parser interface {
	Parse(r io.Reader) (ParsedStatement, error)
}

type EncodingParser interface {
	WithEncoding(encoding string) (Parser, error)
}

type StreamParser interface {
	ParseStream(ctx context.Context, r io.Reader, chunks chan<- TransactionChunk) ([]RowError, error)
}
