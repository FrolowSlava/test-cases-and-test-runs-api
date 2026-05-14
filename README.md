# Test Cases & Test Runs API

REST API сервис для управления тест-кейсами, тестовыми наборами и тестовыми прогонами. Помогает организовать ручное или полуформальное тестирование: создавать проверки, группировать их в наборы, запускать прогоны и фиксировать результаты.

## Стек Технологий

| Компонент | Технология | Версия |
|-----------|------------|--------|
| **Язык** | Go (Golang) | 1.22+ |
| **Фреймворк** | go-chi/chi | v5 |
| **База данных** | PostgreSQL | 16 |
| **Драйвер БД** | pgx | v5 |
| **Аутентификация** | JWT (HS256) | - |
| **Хеширование** | bcrypt | cost=10 |
| **Миграции** | golang-migrate | latest |
| **Контейнеризация** | Docker + Docker Compose | 20.x+ |
| **Документация** | OpenAPI 3.0 + Swagger UI | - |
| **Тестирование** | testcontainers-go + testify | - |

## О Проекте

**Test Cases & Test Runs API** — это сервис, где пользователи создают тест-кейсы (описания проверок), объединяют их в тестовые наборы (suites), запускают тестовые прогоны (runs) и фиксируют результаты выполнения. Система автоматически подсчитывает статистику: сколько тестов прошло, упало или было пропущено.

### Ключевые Возможности

-  **Аутентификация**: Регистрация/логин с JWT-токенами + bcrypt
-  **CRUD тест-кейсов**: Создание, чтение, фильтрация по приоритету/статусу, пагинация
-  **Тестовые наборы**: Группировка кейсов по смыслу (many-to-many связь)
-  **Тестовые прогоны**: Копирование кейсов из набора в прогон с фиксацией результатов
-  **Статистика**: Агрегированные данные (total/passed/failed/skipped) на уровне БД
-  **Пагинация и фильтрация**: Для всех списковых эндпоинтов
-  **OpenAPI 3.0**: Полная документация + интерактивный Swagger UI
-  **16 интеграционных тестов**: Покрытие всей бизнес-логики через testcontainers

### Основной Workflow

1. Пользователь регистрируется и получает токен — `POST /auth/register` → `POST /auth/login`
2. Создаёт тест-кейс (название, шаги, ожидаемый результат, приоритет) — `POST /cases`
3. Создаёт тестовый набор для группировки — `POST /suites`
4. Добавляет кейс в набор (связь many-to-many) — `POST /suites/{id}/cases/{id}`
5. Запускает прогон из набора (кейсы копируются со статусом `not_started`) — `POST /runs?suite_id=...`
6. Фиксирует результат выполнения теста — `POST /runs/{run_id}/results/{case_id}`
7. Получает статистику прогона — `GET /runs/{run_id}/stats` → `{"total":10,"passed":8,"failed":1,"skipped":1}`

## Быстрый Старт

### 1. Настройте окружение
Переменные окружения опциональны — в коде заданы безопасные дефолты для локальной разработки.

### 2. Запустите базу данных

```bash
docker-compose up -d
```
Миграции применяются автоматически (папка migrations).

### 3. Установите зависимости

```bash
go mod tidy
```

### 4. Запустите сервер

```bash
go run cmd/server/main.go
```

### 5. Проверьте работоспособность

```bash
curl.exe -s http://localhost:8080/health
```

### 6. Откройте Swagger UI

```bash
docker compose -f docker-compose.swagger.yaml up -d
```
После этой команды swagger доступен на http://localhost:8081/

## API Endpoints

### Health
- `GET /health` — Проверка состояния сервера

### Auth
- `POST /auth/register` — Регистрация нового пользователя
- `POST /auth/login` — Логин и получение JWT-токена

### Test Cases
- `POST /cases` — Создать тест-кейс
- `GET /cases` — Список кейсов (фильтрация: ?priority=...&status=..., пагинация: ?page=...&limit=...)

### Test Suites
- `POST /suites` — Создать тестовый набор
- `GET /suites` — Список наборов (пагинация)
- `POST /suites/{suite_id}/cases/{case_id}` — Добавить кейс в набор
- `GET /suites/{suite_id}/cases` — Получить все кейсы набора


### Test Runs
- `POST /runs?suite_id=...` — Создать прогон из набора
- `GET /runs` — Список прогонов (фильтрация: ?status=..., пагинация)
- `POST /runs/{run_id}/results/{case_id}` — Обновить результат теста (статус: passed/failed/skipped)
- `GET /runs/{run_id}/stats` — Получить статистику прогона


## Переменные окружения

| Переменная | Описание | Значение по умолчанию |
|------------|----------|----------------------|
| `DB_URL` | Строка подключения к PostgreSQL | `postgres://postgres:postgres@localhost:5433/testmanager?sslmode=disable` |
| `JWT_SECRET` | Секретный ключ для подписи JWT | `dev-secret-key-change-me` |
| `HTTP_ADDR` | Адрес для прослушивания сервера | `:8080` |
| `HTTP_READ_TIMEOUT` | Таймаут чтения запроса | `10s` |
| `HTTP_WRITE_TIMEOUT` | Таймаут отправки ответа | `15s` |
| `HTTP_IDLE_TIMEOUT` | Таймаут простоя соединения | `60s` |

## Примеры curl

### Health Check

```bash
# GET /health — Проверка состояния сервера
Invoke-RestMethod http://localhost:8080/health
```

### Регистрация и логин

```bash
# POST /auth/register — Создать пользователя
$body = @{username="test_admin";password="secure123"} | ConvertTo-Json
Invoke-RestMethod -Uri http://localhost:8080/auth/register -Method Post -ContentType "application/json" -Body $body

# POST /auth/login — Получить токен
$body = @{username="test_admin";password="secure123"} | ConvertTo-Json
$token = (Invoke-RestMethod -Uri http://localhost:8080/auth/login -Method Post -ContentType "application/json" -Body $body).token
Write-Host "Токен: $token"
```

### Тест-кейсы
```bash
# POST /cases — Создать тест-кейс
$headers = @{Authorization="Bearer $token"}
$body = @{
    name="Проверка входа"
    steps="1. Открыть страницу`n2. Ввести данные`n3. Нажать Войти"
    expected_result="Пользователь авторизован"
    priority="critical"
} | ConvertTo-Json
$case = Invoke-RestMethod -Uri http://localhost:8080/cases -Method Post -ContentType "application/json" -Headers $headers -Body $body
$caseId = $case.id
Write-Host "Создан кейс: $($case.name) (ID: $caseId)"

# GET /cases — Список кейсов с фильтрацией
$cases = Invoke-RestMethod -Uri "http://localhost:8080/cases?priority=critical&page=1&limit=10" -Headers $headers
Write-Host "Найдено кейсов: $($cases.total)"
```


### Тестовые наборы

```bash
# POST /suites — Создать набор
$body = @{
    name="Smoke tests"
    description="Базовые проверки перед релизом"
} | ConvertTo-Json
$suite = Invoke-RestMethod -Uri http://localhost:8080/suites -Method Post -ContentType "application/json" -Headers $headers -Body $body
$suiteId = $suite.id
Write-Host "Создан набор: $($suite.name) (ID: $suiteId)"

# POST /suites/{id}/cases/{id} — Добавить кейс в набор
Invoke-RestMethod -Uri "http://localhost:8080/suites/$suiteId/cases/$caseId" -Method Post -Headers $headers
Write-Host "Кейс добавлен в набор"

# GET /suites/{id}/cases — Получить кейсы набора
$casesInSuite = Invoke-RestMethod -Uri "http://localhost:8080/suites/$suiteId/cases" -Headers $headers
Write-Host "Кейсов в наборе: $($casesInSuite.Count)"
```


### Тестовые прогоны и статистика

```bash
# POST /runs?suite_id=... — Создать прогон из набора
$run = Invoke-RestMethod -Uri "http://localhost:8080/runs?suite_id=$suiteId" -Method Post -Headers $headers
$runId = $run.id
Write-Host "Создан прогон (статус: $($run.status))"

# POST /runs/{id}/results/{case_id} — Обновить результат теста
$body = @{status="passed";comment="Все шаги выполнены успешно"} | ConvertTo-Json
Invoke-RestMethod -Uri "http://localhost:8080/runs/$runId/results/$caseId" -Method Post -ContentType "application/json" -Headers $headers -Body $body
Write-Host "Результат обновлён"

# GET /runs/{id}/stats — Получить статистику
$stats = Invoke-RestMethod -Uri "http://localhost:8080/runs/$runId/stats" -Headers $headers
Write-Host "Статистика: $($stats.total) всего, $($stats.passed) прошло, $($stats.failed) упало, $($stats.skipped) пропущено"
```


### Пагинация и фильтрация

```bash
# GET /cases — Фильтрация по приоритету и статусу
$filtered = Invoke-RestMethod -Uri "http://localhost:8080/cases?priority=high&status=active&page=1&limit=5" -Headers $headers
Write-Host "Страница $($filtered.page) из $($filtered.total / $filtered.limit + 1)"

# GET /runs — Фильтрация по статусу прогона
$completedRuns = Invoke-RestMethod -Uri "http://localhost:8080/runs?status=completed" -Headers $headers
Write-Host "Завершённых прогонов: $($completedRuns.total)"
```

### Тесты
Тесты используют `testcontainers-go` и автоматически поднимают чистый PostgreSQL для каждого запуска.

Убедиться, что Docker запущен
```
docker ps
```
Запустить все интеграционные тесты
```
go test -v -tags=integration ./internal/api/integration/...
```