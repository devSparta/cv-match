package httpapi

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"edu.local/backend/internal/document"
)

const maxResumeSize = document.MaxFileSize
const maxUploadBody = maxResumeSize + (64 << 10)
const resumeTTL = 2 * time.Hour

func (app *App) uploadResume(w http.ResponseWriter, r *http.Request) {
	userId := userIDFromContext(r.Context())
	if userId == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBody)
	defer r.Body.Close()

	reader, err := r.MultipartReader()
	if err != nil {
		writeUploadReadError(w, r, err)
		return
	}

	part, err := reader.NextPart()
	if err != nil && err != io.EOF {
		writeUploadReadError(w, r, err)
		return
	}

	if err == io.EOF {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Прикрепите файл", "file")
		return
	}

	if part.FormName() != "file" || part.FileName() == "" {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Ожидается один файл в поле file", "file")
		return
	}

	file := bufio.NewReader(part)
	filePrefix512, err := file.Peek(512)
	if err != nil && err != io.EOF {
		writeUploadReadError(w, r, err)
		return
	}

	if len(filePrefix512) == 0 {
		writeError(w, r, http.StatusUnprocessableEntity, "unprocessable_entity", "Файл пуст", "file")
		return
	}

	typeID, err := document.DetectPrefix(filePrefix512)
	if err != nil {
		writeError(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type",
			"Поддерживаются TXT в UTF-8, DOCX и PDF с текстовым слоем", "file")

		return
	}

	if app.UploadDir == "" {
		writeError(w, r, http.StatusInternalServerError, "internal_error",
			"Хранилище файлов не настроено", "")

		return
	}

	dstFile, err := os.CreateTemp(app.UploadDir, "upload-*."+string(typeID))
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка обработки файла", "")
		return
	}

	dst := struct {
		io.Writer
	}{dstFile}

	written, err := io.Copy(dst, io.LimitReader(file, maxResumeSize+1))
	if written > maxResumeSize {
		writeError(w, r, http.StatusRequestEntityTooLarge, "payload_too_large", "Слишком большой файл", "file")
		dstFile.Close()
		os.Remove(dstFile.Name())
		return
	}

	if err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось сохранить файл", "")
		} else {
			writeUploadReadError(w, r, err)
		}

		dstFile.Close()
		os.Remove(dstFile.Name())
		return
	}

	if _, err = reader.NextPart(); err != io.EOF {
		if err == nil {
			writeError(w, r, http.StatusBadRequest, "bad_request", "Ожидается только один файл в поле file", "file")
		} else {
			writeUploadReadError(w, r, err)
		}

		dstFile.Close()
		os.Remove(dstFile.Name())
		return
	}

	if err = dstFile.Close(); err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка закрытия файла", "")
		os.Remove(dstFile.Name())
		return
	}

	if _, err = document.DetectFile(dstFile.Name()); err != nil {
		os.Remove(dstFile.Name())
		var issue *document.Problem
		if errors.As(err, &issue) {
			status := http.StatusUnprocessableEntity
			if issue.Code == "unsupported_media_type" {
				status = http.StatusUnsupportedMediaType
			}

			writeError(w, r, status, issue.Code, issue.Message, "file")
		} else {
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось проверить сохранённый файл", "")
		}

		return
	}

	query := `INSERT INTO resumes (user_id, storage_name, status, expires_at)
				VALUES ($1, $2, $3, $4)
				RETURNING resume_id, status
			 `

	var resume_id, status string

	row := app.DB.QueryRowContext(r.Context(), query, userId, dstFile.Name(), "accepted", time.Now().Add(resumeTTL))
	err = row.Scan(&resume_id, &status)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка базы данных", "")
		os.Remove(dstFile.Name())
		return
	}

	if status != "accepted" {
		writeError(w, r, http.StatusInternalServerError, "internal_error",
			"Ошибка базы данных: файл не принят", "")

		os.Remove(dstFile.Name())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{
		"resume_id": resume_id,
		"status":    status,
	})
}

func (app *App) getResume(w http.ResponseWriter, r *http.Request) {
	userId := userIDFromContext(r.Context())
	if userId == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return
	}

	resumeId, err := strconv.ParseInt(r.PathValue("resume_id"), 10, 64)
	if err != nil || resumeId <= 0 {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Некорректный ID резюме", "resume_id")
		return
	}

	query := `SELECT user_id, status, rejection_reason, expires_at
		FROM resumes
		WHERE resume_id = $1
		`

	var ownerId, status string
	var rejectionReason sql.NullString
	var expiresAt time.Time

	row := app.DB.QueryRowContext(r.Context(), query, resumeId)
	err = row.Scan(&ownerId, &status, &rejectionReason, &expiresAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "not_found", "Резюме не найдено", "")
			return
		}

		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка базы данных", "")
		return
	}

	if ownerId != userId {
		writeError(w, r, http.StatusForbidden, "forbidden", "Нет доступа к чужому резюме", "")
		return
	}

	if !expiresAt.After(time.Now()) {
		writeError(w, r, http.StatusGone, "resume_expired", "Срок хранения резюме истёк. Загрузите файл заново", "")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"resume_id":        strconv.FormatInt(resumeId, 10),
		"status":           status,
		"rejection_reason": rejectionReason.String,
		"expires_at":       expiresAt,
	})
}

func (app *App) parseResume(w http.ResponseWriter, r *http.Request) {
	userId := userIDFromContext(r.Context())
	if userId == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return
	}

	resumeId, err := strconv.ParseInt(r.PathValue("resume_id"), 10, 64)
	if err != nil || resumeId <= 0 {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Некорректный ID резюме", "resume_id")
		return
	}

	query := `SELECT user_id, storage_name, expires_at
		FROM resumes
		WHERE resume_id = $1`

	var ownerId, storageName string
	var expiresAt time.Time

	row := app.DB.QueryRowContext(r.Context(), query, resumeId)
	if err = row.Scan(&ownerId, &storageName, &expiresAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "not_found", "Резюме не найдено", "")
			return
		}

		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка базы данных", "")
		return
	}

	if ownerId != userId {
		writeError(w, r, http.StatusForbidden, "forbidden", "Нет доступа к чужому резюме", "")
		return
	}

	if !expiresAt.After(time.Now()) {
		writeError(w, r, http.StatusGone, "resume_expired", "Срок хранения резюме истёк. Загрузите файл заново", "")
		return
	}

	file, err := os.Open(storageName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, r, http.StatusGone, "resume_unavailable", "Файл резюме больше недоступен. Загрузите его заново", "")
			return
		}

		writeError(w, r, http.StatusInternalServerError, "internal_error",
			"Не удалось открыть файл", "")

		return
	}

	body, readErr := io.ReadAll(io.LimitReader(file, maxResumeSize+1))
	closeErr := file.Close()

	if readErr != nil || closeErr != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error",
			"Не удалось прочитать файл", "")

		return
	}

	text, parseErr := app.Extractor.Extract(r.Context(), body)
	reason := ""
	errorStatus := http.StatusUnprocessableEntity
	errorCode := "unprocessable_entity"
	if parseErr != nil {
		if r.Context().Err() != nil {
			return
		}

		var issue *document.Problem
		if errors.As(parseErr, &issue) {
			if issue.Code == "document_parser_unavailable" || issue.Code == "document_parser_busy" {
				w.Header().Set("Retry-After", "2")
				writeError(w, r, http.StatusServiceUnavailable, issue.Code, issue.Message, "")
				return
			}

			reason = issue.Message
			if issue.Code == "payload_too_large" {
				errorStatus = http.StatusRequestEntityTooLarge
				errorCode = issue.Code
			}
		} else if errors.Is(parseErr, context.DeadlineExceeded) {
			reason = "Разбор занял слишком много времени. Сохраните упрощённую копию резюме"
		} else {
			reason = "Не удалось прочитать документ. Сохраните его заново как TXT, DOCX или PDF с текстовым слоем"
		}
	}

	status := "parsed"
	var extractedText any = text
	var rejectionReason any

	if reason != "" {
		status = "rejected"
		extractedText = nil
		rejectionReason = reason
	}

	query = `UPDATE resumes
		SET status = $1, extracted_text = $2, rejection_reason = $3
		WHERE resume_id = $4 AND expires_at > now()
		RETURNING resume_id`

	var savedId string
	row = app.DB.QueryRowContext(r.Context(), query,
		status, extractedText, rejectionReason, resumeId)

	if err = row.Scan(&savedId); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, r, http.StatusGone, "resume_unavailable",
				"Резюме удалено или срок хранения истёк. Загрузите файл заново", "")

			return
		}

		writeError(w, r, http.StatusInternalServerError, "internal_error",
			"Ошибка базы данных", "")

		return
	}

	if reason != "" {
		writeError(w, r, errorStatus, errorCode, reason, "")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"resume_id": savedId,
		"status":    status,
	})
}

func (app *App) downloadResume(w http.ResponseWriter, r *http.Request) {
	userId := userIDFromContext(r.Context())
	if userId == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return
	}

	resumeId, err := strconv.ParseInt(r.PathValue("resume_id"), 10, 64)
	if err != nil || resumeId <= 0 {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Некорректный ID резюме", "resume_id")
		return
	}

	query := `SELECT user_id, storage_name, expires_at
		FROM resumes
		WHERE resume_id = $1`

	var ownerId, storageName string
	var expiresAt time.Time

	row := app.DB.QueryRowContext(r.Context(), query, resumeId)
	if err = row.Scan(&ownerId, &storageName, &expiresAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "not_found", "Резюме не найдено", "")
			return
		}

		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка базы данных", "")
		return
	}

	if ownerId != userId {
		writeError(w, r, http.StatusForbidden, "forbidden", "Нет доступа к чужому резюме", "")
		return
	}

	if !expiresAt.After(time.Now()) {
		writeError(w, r, http.StatusGone, "resume_expired", "Срок хранения резюме истёк. Загрузите файл заново", "")
		return
	}

	file, err := os.Open(storageName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, r, http.StatusGone, "resume_unavailable", "Файл резюме больше недоступен. Загрузите его заново", "")
			return
		}

		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось открыть файл", "")
		return
	}

	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		if closeErr := file.Close(); closeErr != nil {
			log.Printf("close resume %d: %v", resumeId, closeErr)
		}

		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось прочитать файл", "")
		return
	}

	typeID, err := document.Detect(file, info.Size())
	if err != nil {
		file.Close()
		writeError(w, r, http.StatusUnprocessableEntity, "unprocessable_entity", "Сохранённый файл повреждён. Загрузите резюме заново", "")
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="resume.`+string(typeID)+`"`)
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	var copyErr error
	if r.Method != http.MethodHead {
		_, copyErr = io.Copy(w, file)
	}

	closeErr := file.Close()

	if copyErr != nil {
		log.Printf("download resume %d: %v", resumeId, copyErr)
	}

	if closeErr != nil {
		log.Printf("close resume %d: %v", resumeId, closeErr)
	}
}

func (app *App) deleteResume(w http.ResponseWriter, r *http.Request) {
	userId := userIDFromContext(r.Context())
	if userId == "" {
		writeError(w, r, http.StatusUnauthorized, "unauthorized", "Требуется вход", "")
		return
	}

	resumeId, err := strconv.ParseInt(r.PathValue("resume_id"), 10, 64)
	if err != nil || resumeId <= 0 {
		writeError(w, r, http.StatusBadRequest, "bad_request", "Некорректный ID резюме", "resume_id")
		return
	}

	query := `SELECT user_id, storage_name
		FROM resumes
		WHERE resume_id = $1`

	var ownerId, storageName string

	row := app.DB.QueryRowContext(r.Context(), query, resumeId)
	if err = row.Scan(&ownerId, &storageName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "not_found", "Резюме не найдено", "")
			return
		}

		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка базы данных", "")
		return
	}

	if ownerId != userId {
		writeError(w, r, http.StatusForbidden, "forbidden", "Нет доступа к чужому резюме", "")
		return
	}

	if err = os.Remove(storageName); err != nil &&
		!errors.Is(err, os.ErrNotExist) {
		log.Printf("remove resume %d: %v", resumeId, err)

		writeError(w, r, http.StatusInternalServerError, "internal_error", "Не удалось удалить файл. Повторите попытку", "")
		return
	}

	query = `DELETE FROM resumes
		WHERE resume_id = $1 AND user_id = $2`

	if _, err = app.DB.ExecContext(r.Context(), query,
		resumeId, userId); err != nil {
		writeError(w, r, http.StatusInternalServerError, "internal_error", "Ошибка базы данных. Повторите удаление", "")
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func writeUploadReadError(w http.ResponseWriter, r *http.Request, err error) {
	var sizeErr *http.MaxBytesError
	if errors.As(err, &sizeErr) {
		writeError(w, r, http.StatusRequestEntityTooLarge, "payload_too_large",
			"Слишком большой запрос загрузки", "file")

		return
	}

	writeError(w, r, http.StatusBadRequest, "bad_request",
		"Некорректный запрос загрузки", "file")
}
