# Backend

Go-сервис авторизации, работы с резюме и фонового анализа.

| Каталог | Назначение |
| --- | --- |
| `cmd/api` | Точка запуска |
| `cmd/probe` | Проверка готовности |
| `internal/app` | Сборка приложения и завершение работы |
| `internal/httpapi` | HTTP API и middleware |
| `internal/auth` | Сеансы, обновление токенов, ограничение входа |
| `internal/analysis` | Хранение задач, воркер, анализатор |
| `internal/document` | TXT, DOCX и PDF с текстовым слоем |
| `internal/database` | PostgreSQL и подготовка учебных пользователей |
| `internal/requestid` | Request ID в context |
| `migrations` | Схема БД |

Тесты находятся рядом с кодом. Из этого каталога:

```bash
go test ./... -count=1
go build ./cmd/api
```

PDF разбирается утилитами Poppler `pdfinfo` и `pdftotext`, установленными в Docker-образе.
Сборка Docker запускает тесты document с настоящим Poppler.
Для локального запуска PDF-теста обе утилиты должны быть доступны для запуска через PATH.
Без них только `TestPDFPopplerIntegration` пропускается явно.

Запуск через Compose, миграции и ручные проверки описаны в [корневом README](../README.md).
Контракт API: [public.openapi.json](../contracts/public.openapi.json).
