package document

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const MaxPDFPages = 50

type limitedOutput struct {
	buffer   bytes.Buffer
	limit    int
	overflow bool
}

func (w *limitedOutput) Write(data []byte) (int, error) {
	if len(data) > w.limit-w.buffer.Len() {
		w.overflow = true

		return 0, errors.New("document output limit exceeded")
	}

	return w.buffer.Write(data)
}

func runCommand(ctx context.Context, name string, args []string, input []byte, limit int) ([]byte, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, problem("document_parser_unavailable", "Разбор PDF временно недоступен. Повторите позже")
	}

	output := &limitedOutput{limit: limit}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout = output
	cmd.Stderr = io.Discard
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	if output.overflow {
		return nil, problem("unprocessable_entity", "В PDF слишком много текста или метаданных. Загрузите сокращённое резюме")
	}

	if err != nil {
		var exitError *exec.ExitError
		if !errors.As(err, &exitError) {
			return nil, problem("document_parser_unavailable", "Разбор PDF временно недоступен. Повторите позже")
		}

		return nil, problem("unprocessable_entity", "Не удалось прочитать PDF. Уберите защиту паролем или сохраните документ заново")
	}

	return output.buffer.Bytes(), nil
}

func (e *Extractor) extractPDF(ctx context.Context, data []byte) (string, error) {
	info, err := e.run(ctx, "pdfinfo", []string{"-"}, data, 32<<10)
	if err != nil {
		return "", err
	}

	pages := 0

	for _, line := range strings.Split(string(info), "\n") {
		if value, found := strings.CutPrefix(line, "Pages:"); found {
			pages, err = strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				pages = 0
			}
		}

		if value, found := strings.CutPrefix(line, "Encrypted:"); found && strings.HasPrefix(strings.TrimSpace(value), "yes") {
			return "", problem("unprocessable_entity", "PDF защищён. Сохраните копию без шифрования и пароля")
		}
	}

	if pages < 1 {
		return "", problem("unprocessable_entity", "Не удалось прочитать страницы PDF. Сохраните документ заново")
	}

	if pages > MaxPDFPages {
		return "", problem("unprocessable_entity", "В PDF больше 50 страниц. Загрузите сокращённое резюме")
	}

	text, err := e.run(ctx, "pdftotext", []string{"-enc", "UTF-8", "-nopgbrk", "-f", "1", "-l", strconv.Itoa(pages), "-", "-"}, data, MaxTextSize)
	if err != nil {
		return "", err
	}

	return string(text), nil
}
