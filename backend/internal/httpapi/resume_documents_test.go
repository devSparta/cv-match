package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func resumeDOCX(t *testing.T, text string) []byte {
	t.Helper()

	var data bytes.Buffer
	archive := zip.NewWriter(&data)

	for name, value := range map[string]string{
		"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":         `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>` + text + `</w:t></w:r></w:p></w:body></w:document>`,
	} {
		file, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := file.Write([]byte(value)); err != nil {
			t.Fatal(err)
		}
	}

	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}

	return data.Bytes()
}

func TestUploadDetectsDOCXAndPDFByContent(t *testing.T) {
	encoded, err := os.ReadFile("../document/testdata/text.pdf.b64")
	if err != nil {
		t.Fatal(err)
	}

	pdf, err := base64.StdEncoding.DecodeString(string(encoded))
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name string
		data []byte
	}{
		{"docx", resumeDOCX(t, "Учебное резюме Go")},
		{"pdf", pdf},
	} {
		t.Run(test.name, func(t *testing.T) {
			app, mock := newTestApp(t)
			app.UploadDir = t.TempDir()
			var storage string
			mock.ExpectQuery(resumeInsertQuery).
				WithArgs("1", uploadPathArg{app.UploadDir, &storage}, "accepted", sqlmock.AnyArg()).
				WillReturnRows(sqlmock.NewRows([]string{"resume_id", "status"}).AddRow("1", "accepted"))

			body, contentType := resumeForm(t, "file", string(test.data), false)
			w := resumeRequest(t, app, "POST", "/api/v1/resumes", bytes.NewReader(body), contentType, "1")
			if w.Code != 201 || filepath.Ext(storage) != "."+test.name {
				t.Fatalf("upload %d: %s, path %s", w.Code, w.Body.String(), storage)
			}

			mock.ExpectQuery(resumeFileQuery).WithArgs(int64(1)).
				WillReturnRows(sqlmock.NewRows([]string{"user_id", "storage_name", "expires_at"}).AddRow("1", storage, time.Now().Add(time.Hour)))

			w = resumeRequest(t, app, "GET", "/api/v1/resumes/1/file", nil, "", "1")
			if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), test.data) ||
				w.Header().Get("Content-Disposition") != `attachment; filename="resume.`+test.name+`"` {
				t.Fatalf("download %d: %v", w.Code, w.Header())
			}
		})
	}
}

func TestUploadRejectsZIPMasqueradingAsDOCXAndRemovesFile(t *testing.T) {
	app, _ := newTestApp(t)
	app.UploadDir = t.TempDir()
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	file, err := archive.Create("fake.txt")
	if err != nil {
		t.Fatal(err)
	}

	file.Write([]byte("synthetic text"))
	archive.Close()
	body, contentType := resumeForm(t, "file", data.String(), false)
	w := resumeRequest(t, app, "POST", "/api/v1/resumes", bytes.NewReader(body), contentType, "1")
	checkAPIError(t, w, http.StatusUnsupportedMediaType, "unsupported_media_type")
	checkAPIErrorField(t, w, "file")
	assertNoResumeFiles(t, app.UploadDir)
}

func TestParseDOCXSavesTextOrRejection(t *testing.T) {
	for _, text := range []string{"Учебное резюме Go", ""} {
		t.Run(text, func(t *testing.T) {
			app, mock := newTestApp(t)
			path := filepath.Join(t.TempDir(), "resume.docx")
			if err := os.WriteFile(path, resumeDOCX(t, text), 0600); err != nil {
				t.Fatal(err)
			}

			mock.ExpectQuery(resumeFileQuery).WithArgs(int64(1)).
				WillReturnRows(sqlmock.NewRows([]string{"user_id", "storage_name", "expires_at"}).AddRow("1", path, time.Now().Add(time.Hour)))

			if text == "" {
				mock.ExpectQuery(resumeUpdateQuery).WithArgs("rejected", nil, sqlmock.AnyArg(), int64(1)).
					WillReturnRows(sqlmock.NewRows([]string{"resume_id"}).AddRow("1"))
			} else {
				mock.ExpectQuery(resumeUpdateQuery).WithArgs("parsed", text, nil, int64(1)).
					WillReturnRows(sqlmock.NewRows([]string{"resume_id"}).AddRow("1"))
			}

			w := resumeRequest(t, app, "POST", "/api/v1/resumes/1/parse", nil, "", "1")
			if text == "" {
				checkAPIError(t, w, 422, "unprocessable_entity")
			} else if w.Code != 200 {
				t.Fatalf("parse %d: %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestParseUnavailableDoesNotRejectResume(t *testing.T) {
	app, mock := newTestApp(t)
	app.Extractor = nil
	path := filepath.Join(t.TempDir(), "resume.txt")
	if err := os.WriteFile(path, []byte("synthetic resume"), 0600); err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery(resumeFileQuery).WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{"user_id", "storage_name", "expires_at"}).AddRow("1", path, time.Now().Add(time.Hour)))

	w := resumeRequest(t, app, "POST", "/api/v1/resumes/1/parse", nil, "", "1")
	checkAPIError(t, w, 503, "document_parser_unavailable")
	if w.Header().Get("Retry-After") != "2" || strings.Contains(w.Body.String(), path) {
		t.Fatal("temporary error must be retryable without exposing a path")
	}
}
