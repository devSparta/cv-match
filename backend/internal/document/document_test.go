package document

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

func makeDOCX(t *testing.T, body string, extra map[string]string) []byte {
	t.Helper()

	files := map[string]string{
		"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="` + documentContentType + `"/></Types>`,
		"_rels/.rels":         `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<w:document xmlns:w="` + wordNamespace + `"><w:body>` + body + `</w:body></w:document>`,
	}

	for name, data := range extra {
		files[name] = data
	}

	var data bytes.Buffer
	archive := zip.NewWriter(&data)

	for name, value := range files {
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

func checkProblem(t *testing.T, err error, code string) {
	t.Helper()

	var issue *Problem
	if !errors.As(err, &issue) || issue.Code != code || issue.Message == "" {
		t.Fatalf("expected %s, got %v", code, err)
	}
}

func TestDOCXExtractsParagraphsTablesAndUTF8(t *testing.T) {
	data := makeDOCX(t, `<w:p><w:r><w:t>Учебное резюме</w:t><w:tab/><w:t>Go</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>PostgreSQL</w:t></w:r></w:p></w:tc></w:tr></w:tbl>`, nil)
	text, err := NewExtractor().Extract(context.Background(), data)
	if err != nil || text != "Учебное резюме\tGo\nPostgreSQL" {
		t.Fatalf("text: %q, err: %v", text, err)
	}
}

func TestDOCXRejectsInvalidOrExpandingArchives(t *testing.T) {
	for _, test := range []struct {
		name  string
		extra map[string]string
		body  string
		code  string
	}{
		{"macro", map[string]string{"word/vbaProject.bin": "macro"}, "", "unsupported_media_type"},
		{"wrong content type", map[string]string{"[Content_Types].xml": `<Types/>`}, "", "unsupported_media_type"},
		{"external document", map[string]string{"_rels/.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Target="https://example.invalid/file" TargetMode="External"/></Relationships>`}, "", "unsupported_media_type"},
		{"broken XML", map[string]string{"word/document.xml": `<w:document`}, "", "unprocessable_entity"},
		{"empty document", nil, `<w:p/>`, "unprocessable_entity"},
		{"image only", nil, `<w:p><w:r><w:drawing/></w:r></w:p>`, "unprocessable_entity"},
		{"expansion limit", map[string]string{"word/large.bin": strings.Repeat("a", maxArchiveSize+1)}, "", "unprocessable_entity"},
		{"text limit", nil, `<w:p><w:r><w:t>` + strings.Repeat("a", MaxTextSize+1) + `</w:t></w:r></w:p>`, "unprocessable_entity"},
		{"deep XML", nil, strings.Repeat(`<w:p>`, 130) + strings.Repeat(`</w:p>`, 130), "unprocessable_entity"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewExtractor().Extract(context.Background(), makeDOCX(t, test.body, test.extra))
			checkProblem(t, err, test.code)
		})
	}

	_, err := NewExtractor().Extract(context.Background(), []byte("PK\x03\x04not a ZIP"))
	checkProblem(t, err, "unsupported_media_type")
}

func TestExtractTextValidationAndLimits(t *testing.T) {
	for _, data := range [][]byte{
		[]byte(" \t\r\n"),
		[]byte("\uFEFF"),
		[]byte(strings.Repeat("a", 512) + "\x00"),
		[]byte(strings.Repeat("a", MaxTextSize+1)),
	} {
		_, err := NewExtractor().Extract(context.Background(), data)
		checkProblem(t, err, "unprocessable_entity")
	}

	_, err := NewExtractor().Extract(context.Background(), bytes.Repeat([]byte("a"), MaxFileSize+1))
	checkProblem(t, err, "payload_too_large")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewExtractor().Extract(ctx, []byte("hello")); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled extraction must stop")
	}
}

func TestPDFInvokesBoundedExtractionAndRejectsUnsupportedDocuments(t *testing.T) {
	for _, test := range []struct {
		name string
		info string
		text string
		code string
	}{
		{"text", "Pages: 2\nEncrypted: no\n", "Учебное резюме", ""},
		{"scan", "Pages: 1\nEncrypted: no\n", "\f\n", "unprocessable_entity"},
		{"too many pages", "Pages: 51\n", "", "unprocessable_entity"},
		{"encrypted", "Pages: 1\nEncrypted: yes (print:yes copy:yes)\n", "", "unprocessable_entity"},
		{"broken metadata", "not PDF metadata", "", "unprocessable_entity"},
	} {
		t.Run(test.name, func(t *testing.T) {
			extractor := NewExtractor()
			calls := 0
			extractor.run = func(ctx context.Context, name string, args []string, input []byte, limit int) ([]byte, error) {
				calls++
				if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > ParseTimeout {
					t.Fatal("subprocess must have a bounded deadline")
				}

				if !bytes.HasPrefix(input, []byte("%PDF-")) {
					t.Fatal("input must be passed on stdin")
				}

				if name == "pdfinfo" {
					if !reflect.DeepEqual(args, []string{"-"}) || limit != 32<<10 {
						t.Fatal("unexpected metadata command")
					}

					return []byte(test.info), nil
				}

				if name != "pdftotext" || limit != MaxTextSize || args[len(args)-1] != "-" || args[len(args)-2] != "-" {
					t.Fatal("unexpected text command")
				}

				return []byte(test.text), nil
			}
			text, err := extractor.Extract(context.Background(), []byte("%PDF-1.7\n"))
			if test.code != "" {
				checkProblem(t, err, test.code)
			} else if err != nil || text != test.text || calls != 2 {
				t.Fatalf("text %q, calls %d, err %v", text, calls, err)
			}
		})
	}
}

func TestExtractorBusyAndUnavailable(t *testing.T) {
	extractor := NewExtractor()
	extractor.slots <- struct{}{}
	extractor.slots <- struct{}{}
	_, err := extractor.Extract(context.Background(), []byte("hello"))
	checkProblem(t, err, "document_parser_busy")
	_, err = runCommand(context.Background(), "missing-cv-match-pdf-tool", nil, nil, 100)
	checkProblem(t, err, "document_parser_unavailable")
}

func TestPDFHelperProcess(t *testing.T) {
	if os.Getenv("CV_DOCUMENT_HELPER") != "1" {
		return
	}

	switch os.Getenv("CV_DOCUMENT_HELPER_MODE") {
	case "overflow":
		os.Stdout.Write(bytes.Repeat([]byte("x"), 4096))
	case "timeout":
		time.Sleep(time.Minute)
	case "invalid":
		os.Exit(1)
	default:
		os.Stdout.WriteString("synthetic text")
	}

	os.Exit(0)
}

func TestCommandProcessLimitsAndErrors(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	for _, mode := range []string{"success", "overflow", "timeout", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("CV_DOCUMENT_HELPER", "1")
			t.Setenv("CV_DOCUMENT_HELPER_MODE", mode)
			timeout := 5 * time.Second
			if mode == "timeout" {
				timeout = 100 * time.Millisecond
			}

			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			output, err := runCommand(ctx, executable, []string{"-test.run=^TestPDFHelperProcess$"}, nil, 100)

			switch mode {
			case "success":
				if err != nil || string(output) != "synthetic text" {
					t.Fatal("unexpected command output", err)
				}

			case "timeout":
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatal("process must stop at deadline", err)
				}

			default:
				checkProblem(t, err, "unprocessable_entity")
			}
		})
	}
}

func TestPDFPopplerIntegration(t *testing.T) {
	for _, name := range []string{"pdfinfo", "pdftotext"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Skip("PDF integration requires Poppler pdfinfo and pdftotext in PATH")
		}

		t.Logf("%s: %s", name, path)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err = exec.CommandContext(ctx, path, "-v").CombinedOutput()
		cancel()
		if err != nil {
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				t.Skipf("PDF integration cannot execute %s: %v", name, err)
			}

			t.Fatalf("PDF tool %s is installed but unavailable: %v", name, err)
		}
	}

	for _, test := range []struct {
		name string
		want string
	}{
		{"text.pdf", "Synthetic resume: Go developer."},
		{"scan.pdf", ""},
	} {
		encoded, err := os.ReadFile("testdata/" + test.name + ".b64")
		if err != nil {
			t.Fatal(err)
		}

		data, err := base64.StdEncoding.DecodeString(string(encoded))
		if err != nil {
			t.Fatal(err)
		}

		text, err := NewExtractor().Extract(context.Background(), data)
		if test.want == "" {
			checkProblem(t, err, "unprocessable_entity")
		} else if err != nil || text != test.want {
			t.Fatalf("%s: %q %v", test.name, text, err)
		}
	}
}
