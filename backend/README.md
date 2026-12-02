# Backend

Go-сервис авторизации и работы с учебными резюме.

- `main.go` — запуск, подключение к БД, seed, маршруты и завершение сервера.
- `api.go` — вход, текущий пользователь, выход и проверка сеанса.
- `support.go` — сеансы, cookie и JSON-ответы.
- `login_limiter.go` — ограничение попыток входа.
- `resumes.go` — загрузка, состояние, разбор, скачивание и удаление резюме.
- `resume_cleanup.go` — очистка просроченных файлов и записей БД.
- `migrations/001_schema.sql` — таблицы пользователей и анализов.
- `migrations/002_resumes.sql` — таблица резюме.
- `api_test.go`, `support_test.go`, `resumes_test.go` — автоматические тесты.

Тесты из этого каталога:

```bash
go test ./... -count=1 -v
```

Docker для этих тестов не требуется. Запуск через Compose, применение
миграций, подготовка пользователей и ручная проверка API описаны
в [корневом README](../README.md). Контракт API —
[`contracts/public.openapi.json`](../contracts/public.openapi.json).
