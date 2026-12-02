package httpdelivery

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/2inxs/openbanking-service/internal/usecase/analytics"

	"github.com/2inxs/openbanking-service/internal/usecase/account"
	"github.com/2inxs/openbanking-service/internal/usecase/transaction"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/usecase/banksync"
	"github.com/2inxs/openbanking-service/internal/usecase/currency"
	"github.com/2inxs/openbanking-service/internal/usecase/statement"
)

type apiError struct {
	status  int
	code    string
	message string
}

func resolveError(err error) apiError {
	switch {
	case errors.Is(err, statement.ErrAccountNotFound):
		return apiError{http.StatusNotFound, "account.not_found", "Счёт не найден"}
	case errors.Is(err, statement.ErrFileTooLarge):
		return apiError{http.StatusRequestEntityTooLarge, "statement.file_too_large", "Размер файла превышает 10 МиБ"}
	case errors.Is(err, statement.ErrEmptyStatement), errors.Is(err, statement.ErrInvalidHeader),
		errors.Is(err, statement.ErrTooManyRows), errors.Is(err, statement.ErrMalformedFile),
		errors.Is(err, statement.ErrUnsupportedEncoding), errors.Is(err, statement.ErrValidationFailed),
		errors.Is(err, statement.ErrTargetNotWritable), errors.Is(err, statement.ErrAccountNumberMismatch),
		errors.Is(err, statement.ErrAccountCurrencyMismatch):
		return apiError{http.StatusBadRequest, "statement.invalid_file", "Выписка некорректна или не соответствует счёту"}
	case errors.Is(err, currency.ErrInvalidCurrency):
		return apiError{http.StatusBadRequest, "currency.invalid_code", "Некорректный код валюты"}
	case errors.Is(err, currency.ErrRateNotFound):
		return apiError{http.StatusNotFound, "currency.rate_not_found", "Курс для указанной валюты не найден"}
	case errors.Is(err, banksync.ErrBankNotFound):
		return apiError{http.StatusBadRequest, "bank.not_found", "Банк не найден"}
	case errors.Is(err, banksync.ErrConnectionNotFound):
		return apiError{http.StatusNotFound, "connection.not_found", "Подключение не найдено"}
	case errors.Is(err, banksync.ErrBankUnauthorized),
		errors.Is(err, banksync.ErrBankUnavailable),
		errors.Is(err, banksync.ErrBankInvalidData):
		return apiError{http.StatusBadGateway, "bank.unavailable", "Банк временно недоступен"}
	case errors.Is(err, banksync.ErrSyncInProgress):
		return apiError{http.StatusConflict, "connection.sync_in_progress", "Синхронизация уже выполняется, повторите позже"}
	case errors.Is(err, banksync.ErrConnectionNotSyncable):
		return apiError{http.StatusConflict, "connection.not_syncable", "Подключение недоступно для синхронизации, подключите банк заново"}

	case errors.Is(err, domain.ErrAccountNotFound):
		return apiError{http.StatusNotFound, "account.not_found", "Счёт не найден"}
	case errors.Is(err, account.ErrInvalidInput), errors.Is(err, transaction.ErrInvalidInput), errors.Is(err, analytics.ErrInvalidInput):
		return apiError{http.StatusBadRequest, "validation.invalid_input", "Некорректные параметры запроса"}
	default:
		return apiError{http.StatusInternalServerError, "internal.error", "Внутренняя ошибка сервера"}
	}
}

func writeUsecaseError(w http.ResponseWriter, r *http.Request, err error) {
	e := resolveError(err)
	if e.status >= http.StatusInternalServerError {
		slog.ErrorContext(r.Context(), "request failed",
			"method", r.Method, "path", r.URL.Path, "err", err)
	}
	writeError(w, e.status, e.code, e.message)
}
