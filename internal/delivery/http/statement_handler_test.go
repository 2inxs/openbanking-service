package httpdelivery_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	httpdelivery "github.com/2inxs/openbanking-service/internal/delivery/http"
	"github.com/2inxs/openbanking-service/internal/domain"
	"github.com/2inxs/openbanking-service/internal/usecase/statement"
)

type uploadImporter struct {
	calls   int
	command statement.ImportCommand
	content string
	err     error
}

func (s *uploadImporter) Import(_ context.Context, cmd statement.ImportCommand) (statement.ImportResult, error) {
	s.calls++
	s.command = cmd
	raw, err := io.ReadAll(cmd.Reader)
	if err != nil {
		return statement.ImportResult{}, err
	}
	s.content = string(raw)
	return statement.ImportResult{ImportID: "import-1", AccountID: cmd.AccountID, ImportedCount: 2,
		RowErrors: []statement.RowError{{Row: 3, Message: "invalid date"}}}, s.err
}

func uploadRequest(t *testing.T, fields [][2]string, names []string, contents []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, field := range fields {
		if err := w.WriteField(field[0], field[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range names {
		part, err := w.CreateFormFile("file", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(contents); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/statements/import", &body)
	r.Header.Set("Content-Type", w.FormDataContentType())
	return r
}

func TestStatementUploadHTTP(t *testing.T) {
	fields := [][2]string{{"account_id", string(activeAccID)}, {"encoding", "windows-1251"}}
	importer := &uploadImporter{}
	mux := http.NewServeMux()
	httpdelivery.NewStatementHandler(importer, func(*http.Request) domain.UserID { return testUserID }).RegisterRoutes(mux)
	r := uploadRequest(t, fields, []string{"test.csv"}, []byte("payload"))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 || importer.calls != 1 || importer.command.UserID != testUserID ||
		importer.command.AccountID != activeAccID || importer.command.Encoding != "windows-1251" || importer.content != "payload" ||
		!strings.Contains(w.Body.String(), `"status":"completed"`) {
		t.Fatalf("status=%d body=%s command=%+v", w.Code, w.Body, importer.command)
	}
}

func TestStatementUploadRejectsInvalidRequests(t *testing.T) {
	valid := [][2]string{{"account_id", string(activeAccID)}}
	for _, tc := range []struct {
		name   string
		fields [][2]string
		files  []string
		size   int
		status int
	}{
		{"missing account", nil, []string{"a.csv"}, 1, 400},
		{"invalid UUID", [][2]string{{"account_id", "bad"}}, []string{"a.csv"}, 1, 400},
		{"missing file", valid, nil, 1, 400},
		{"multiple files", valid, []string{"a.csv", "b.csv"}, 1, 400},
		{"duplicate account", append(append([][2]string{}, valid...), valid...), []string{"a.csv"}, 1, 400},
		{"client user ID", append(append([][2]string{}, valid...), [2]string{"user_id", "attacker"}), []string{"a.csv"}, 1, 400},
		{"format", valid, []string{"a.exe"}, 1, 400},
		{"encoding", append(append([][2]string{}, valid...), [2]string{"encoding", "koi8-r"}), []string{"a.csv"}, 1, 400},
		{"xlsx encoding", append(append([][2]string{}, valid...), [2]string{"encoding", "windows-1251"}), []string{"a.xlsx"}, 1, 400},
		{"file too large", valid, []string{"a.csv"}, statement.MaxFileSize + 1, 413},
		{"body too large", valid, []string{"a.csv"}, statement.MaxFileSize + (2 << 20), 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			importer := &uploadImporter{}
			h := httpdelivery.NewStatementHandler(importer, func(*http.Request) domain.UserID { return testUserID })
			w := httptest.NewRecorder()
			h.Import(w, uploadRequest(t, tc.fields, tc.files, bytes.Repeat([]byte("x"), tc.size)))
			if w.Code != tc.status || importer.calls != 0 {
				t.Fatalf("status=%d body=%s calls=%d", w.Code, w.Body, importer.calls)
			}
		})
	}
	for _, contentType := range []string{"", "application/json", "broken; \"", "multipart/form-data; boundary=broken"} {
		r := httptest.NewRequest("POST", "/api/v1/statements/import", strings.NewReader("broken"))
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		httpdelivery.NewStatementHandler(&uploadImporter{}, nil).Import(w, r)
		want := 415
		if contentType == "multipart/form-data; boundary=broken" {
			want = 400
		}
		if w.Code != want {
			t.Fatalf("invalid multipart status=%d", w.Code)
		}
	}
}

func TestStatementUploadAllowsExactFileLimitAndCleansTemporaryFiles(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Setenv("TEMP", temp)
	t.Setenv("TMP", temp)
	importer := &uploadImporter{}
	r := uploadRequest(t, [][2]string{{"account_id", string(activeAccID)}}, []string{"a.csv"}, bytes.Repeat([]byte("x"), statement.MaxFileSize))
	w := httptest.NewRecorder()
	httpdelivery.NewStatementHandler(importer, func(*http.Request) domain.UserID { return testUserID }).Import(w, r)
	if w.Code != 200 || len(importer.content) != statement.MaxFileSize {
		t.Fatalf("status=%d", w.Code)
	}
	if _, err := r.MultipartForm.File["file"][0].Open(); err == nil {
		t.Fatal("multipart temporary file was not removed")
	}
}

func TestStatementUploadErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		text   string
	}{
		{statement.ErrAccountNotFound, 404, "account.not_found"},
		{statement.ErrAccountNumberMismatch, 400, "statement.invalid_file"},
		{statement.ErrAccountCurrencyMismatch, 400, "statement.invalid_file"},
		{statement.ErrTargetNotWritable, 400, "statement.invalid_file"},
		{statement.ErrFileTooLarge, 413, "statement.file_too_large"},
		{statement.ErrValidationFailed, 400, `"row":3`},
		{errors.New("secret database details"), 500, "internal.error"},
	} {
		w := httptest.NewRecorder()
		httpdelivery.NewStatementHandler(&uploadImporter{err: tc.err}, func(*http.Request) domain.UserID { return testUserID }).Import(w,
			uploadRequest(t, [][2]string{{"account_id", string(activeAccID)}}, []string{"a.csv"}, []byte("data")))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.text) || strings.Contains(w.Body.String(), "secret database") {
			t.Fatalf("status=%d body=%s", w.Code, w.Body)
		}
	}
}
