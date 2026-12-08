package document

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxFileSize = 2 << 20
const MaxTextSize = 256 << 10
const ParseTimeout = 10 * time.Second

type Type string

const TXT Type = "txt"
const PDF Type = "pdf"
const DOCX Type = "docx"

type Problem struct {
	Code    string
	Message string
}

func (p *Problem) Error() string {
	return p.Message
}

func problem(code string, message string) error {
	return &Problem{
		Code:    code,
		Message: message,
	}
}

func DetectPrefix(prefix []byte) (Type, error) {
	if bytes.HasPrefix(prefix, []byte("%PDF-")) {
		return PDF, nil
	}

	if bytes.HasPrefix(prefix, []byte("PK\x03\x04")) {
		return DOCX, nil
	}

	mType, _, err := mime.ParseMediaType(http.DetectContentType(prefix))
	if err == nil && mType == "text/plain" {
		return TXT, nil
	}

	return "", problem("unsupported_media_type", "Поддерживаются TXT в UTF-8, DOCX и PDF с текстовым слоем")
}

func DetectFile(path string) (Type, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}

	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return "", err
	}

	if !info.Mode().IsRegular() || info.Size() > MaxFileSize {
		return "", problem("payload_too_large", "Загрузите файл размером до 2 МБ")
	}

	return Detect(file, info.Size())
}

func Detect(file io.ReaderAt, size int64) (Type, error) {
	prefix := make([]byte, 512)
	n, err := file.ReadAt(prefix, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}

	typeID, err := DetectPrefix(prefix[:n])
	if err != nil {
		return "", err
	}

	if typeID == DOCX {
		_, err = openDOCX(file, size)
	}

	return typeID, err
}

type Extractor struct {
	slots chan struct{}
	run   func(context.Context, string, []string, []byte, int) ([]byte, error)
}

func NewExtractor() *Extractor {
	return &Extractor{
		slots: make(chan struct{}, 2),
		run:   runCommand,
	}
}

func (e *Extractor) Extract(ctx context.Context, data []byte) (string, error) {
	if len(data) > MaxFileSize {
		return "", problem("payload_too_large", "Загрузите файл размером до 2 МБ")
	}

	if e == nil {
		return "", problem("document_parser_unavailable", "Разбор документов временно недоступен. Повторите позже")
	}

	select {
	case e.slots <- struct{}{}:
		defer func() { <-e.slots }()
	default:
		return "", problem("document_parser_busy", "Сервис разбирает другие документы. Повторите позже")
	}

	ctx, cancel := context.WithTimeout(ctx, ParseTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return "", err
	}

	typeID, err := DetectPrefix(data)
	if err != nil {
		return "", err
	}

	var text string

	switch typeID {
	case TXT:
		text = string(data)
	case DOCX:
		text, err = extractDOCX(ctx, data)
	case PDF:
		text, err = e.extractPDF(ctx, data)
	}

	if err != nil {
		return "", err
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	if !utf8.ValidString(text) || strings.ContainsRune(text, '\x00') {
		return "", problem("unprocessable_entity", "Не удалось прочитать текст. Сохраните резюме как TXT в UTF-8, DOCX или PDF с текстовым слоем")
	}

	text = strings.TrimSpace(strings.TrimPrefix(text, "\uFEFF"))
	if len(text) > MaxTextSize {
		return "", problem("unprocessable_entity", "В документе слишком много текста. Загрузите сокращённое резюме")
	}

	if text == "" {
		return "", problem("unprocessable_entity", "В файле не найден текст. Для сканов распознавание пока недоступно; загрузите текстовое резюме")
	}

	return text, nil
}
