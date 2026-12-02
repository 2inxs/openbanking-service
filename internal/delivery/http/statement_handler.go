package httpdelivery

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/usecase/statement"
)

type StatementImporter interface {
	Import(context.Context, statement.ImportCommand) (statement.ImportResult, error)
}

type StatementHandler struct {
	importer    StatementImporter
	currentUser func(*http.Request) domain.UserID
}

type ImportRowErrorResponse struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

type ImportReportResponse struct {
	ImportID      string                   `json:"import_id"`
	AccountID     string                   `json:"account_id"`
	Status        string                   `json:"status"`
	ImportedCount int                      `json:"imported_count"`
	SkippedCount  int                      `json:"skipped_count"`
	ErrorCount    int                      `json:"error_count"`
	RowErrors     []ImportRowErrorResponse `json:"row_errors,omitempty"`
}

func NewStatementHandler(importer StatementImporter, currentUser func(*http.Request) domain.UserID) *StatementHandler {
	return &StatementHandler{importer: importer, currentUser: currentUser}
}

func (h *StatementHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/statements/import", h.Import)
}

func (h *StatementHandler) Import(w http.ResponseWriter, r *http.Request) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		writeError(w, 400, "statement.invalid_multipart", "Ожидается multipart/form-data")
		return
	}
	if mediaType != "multipart/form-data" {
		writeError(w, 415, "statement.unsupported_media_type", "Ожидается multipart/form-data")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, statement.MaxFileSize+(1<<20))
	err = r.ParseMultipartForm(1 << 20)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, 413, "statement.file_too_large", "Превышен размер файла или запроса")
		} else {
			writeError(w, 400, "statement.invalid_multipart", "Некорректный multipart-запрос")
		}
		return
	}
	form := r.MultipartForm
	for name, values := range form.Value {
		if (name != "account_id" && name != "encoding") || len(values) != 1 {
			writeError(w, 400, "statement.invalid_parameters", "Некорректные поля запроса")
			return
		}
	}
	value := func(name string) string {
		if values := form.Value[name]; len(values) == 1 {
			return values[0]
		}
		return ""
	}
	accountID := strings.TrimSpace(value("account_id"))
	if !isUUID(accountID) {
		writeError(w, 400, "statement.invalid_account_id", "Требуется UUID счёта")
		return
	}
	files := form.File["file"]
	if len(form.File) != 1 || len(files) != 1 {
		writeError(w, 400, "statement.file_required", "Требуется ровно один файл в поле file")
		return
	}
	file := files[0]
	if file.Size > statement.MaxFileSize {
		writeError(w, 413, "statement.file_too_large", "Размер файла превышает 10 МиБ")
		return
	}
	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(file.Filename)), ".")
	if format != "csv" && format != "xlsx" {
		writeError(w, 400, "statement.invalid_format", "Поддерживаются CSV и XLSX")
		return
	}
	encoding := strings.ToLower(strings.TrimSpace(value("encoding")))
	if encoding == "" {
		encoding = "utf-8"
	}
	if (encoding != "utf-8" && encoding != "windows-1251") || (format == "xlsx" && encoding != "utf-8") {
		writeError(w, 400, "statement.invalid_encoding", "Windows-1251 поддерживается только для CSV")
		return
	}
	reader, err := file.Open()
	if err != nil {
		writeUsecaseError(w, r, err)
		return
	}
	defer reader.Close()
	result, err := h.importer.Import(r.Context(), statement.ImportCommand{
		UserID: h.currentUser(r), AccountID: domain.AccountID(accountID),
		FileName: file.Filename, Format: format, Encoding: encoding, Reader: reader,
	})
	if err != nil {
		if errors.Is(err, statement.ErrValidationFailed) {
			if len(result.RowErrors) > statement.MaxCollectedRowErrors {
				result.RowErrors = result.RowErrors[:statement.MaxCollectedRowErrors]
			}
			rows := make([]ImportRowErrorResponse, 0, len(result.RowErrors))
			for _, row := range result.RowErrors {
				rows = append(rows, ImportRowErrorResponse{Row: row.Row, Message: row.Message})
			}
			writeJSON(w, 400, struct {
				Code      string                   `json:"code"`
				Message   string                   `json:"message"`
				RowErrors []ImportRowErrorResponse `json:"row_errors"`
			}{"statement.invalid_rows", "Выписка содержит некорректные строки; операции не сохранены", rows})
			return
		}
		writeUsecaseError(w, r, err)
		return
	}
	writeJSON(w, 200, ImportReportResponse{
		ImportID: string(result.ImportID), AccountID: string(result.AccountID), Status: "completed",
		ImportedCount: result.ImportedCount, SkippedCount: result.SkippedCount, ErrorCount: 0,
	})
}
