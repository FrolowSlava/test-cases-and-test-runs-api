// Файл имеет //go:build integration → он не компилируется при обычной сборке
// VS Code/gopls показывает ошибки, потому что не может разрешить импорты без флага -tags=integration
// Это не ошибка — это особенность работы с build tags

//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/example/testmanager/internal/api/routes"
	"github.com/example/testmanager/internal/config"
	"github.com/example/testmanager/internal/repository"
	"github.com/example/testmanager/internal/service"
)

// getTestDBURL возвращает connection string к тестовой БД
// Использует существующий контейнер из docker-compose
func getTestDBURL() string {
	// Проверяем переменную окружения (для CI/CD)
	if url := os.Getenv("TEST_DB_URL"); url != "" {
		return url
	}
	// Локальный дефолт: контейнер testmanager-db из docker-compose
	return "postgres://postgres:postgres@localhost:5433/testmanager?sslmode=disable"
}

type testCtx struct {
	t       *testing.T
	ctx     context.Context
	cancel  context.CancelFunc
	pool    *pgxpool.Pool
	router  *chi.Mux
	jwtSec  string
	token   string
	suiteID string
	caseID  string
	runID   string
}

// setupTest подключается к существующей БД и инициализирует приложение
func setupTest(t *testing.T) *testCtx {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	connStr := getTestDBURL()

	// Подключаемся к БД
	pool, err := pgxpool.New(ctx, connStr)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	// Проверяем соединение
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("cannot connect to test db: %v\n Убедитесь, что контейнер запущен: docker compose up -d", err)
	}

	// Инициализируем роутер
	cfg := &config.Config{JWTSecret: "test-secret-key-for-integration-tests"}
	caseRepo := repository.NewCaseRepo(pool)
	runRepo := repository.NewRunRepo(pool)
	caseSvc := service.NewCaseService(caseRepo)
	runSvc := service.NewRunService(runRepo)

	router := chi.NewRouter()
	routes.Setup(router, cfg.JWTSecret, pool, caseSvc, runSvc)

	return &testCtx{
		t: t, ctx: ctx, cancel: cancel, pool: pool,
		router: router, jwtSec: cfg.JWTSecret,
	}
}

// cleanDB очищает тестовые данные между тестами (опционально)
func (tc *testCtx) cleanDB() {
	// Очищаем в обратном порядке из-за внешних ключей
	_, _ = tc.pool.Exec(tc.ctx, "DELETE FROM test_run_results")
	_, _ = tc.pool.Exec(tc.ctx, "DELETE FROM test_runs")
	_, _ = tc.pool.Exec(tc.ctx, "DELETE FROM test_suite_cases")
	_, _ = tc.pool.Exec(tc.ctx, "DELETE FROM test_suites")
	_, _ = tc.pool.Exec(tc.ctx, "DELETE FROM test_cases")
	_, _ = tc.pool.Exec(tc.ctx, "DELETE FROM users WHERE username LIKE 'testuser%' OR username LIKE '%user'")
}

func (tc *testCtx) registerAndLogin(username, password string) string {
	tc.doRequest("POST", "/auth/register", map[string]string{
		"username": username, "password": password,
	}, http.StatusCreated)

	resp := tc.doRequest("POST", "/auth/login", map[string]string{
		"username": username, "password": password,
	}, http.StatusOK)

	var loginResp map[string]string
	require.NoError(tc.t, json.Unmarshal(resp.Body.Bytes(), &loginResp))
	return loginResp["token"]
}

// doRequest — хелпер для отправки HTTP-запросов
// Исправлено: используем io.Reader вместо *bytes.Buffer для поддержки nil-тела
func (tc *testCtx) doRequest(method, path string, body interface{}, expectedStatus int) *httptest.ResponseRecorder {
	var reqBody io.Reader // SИзменено: io.Reader вместо *bytes.Buffer

	if body != nil {
		data, err := json.Marshal(body)
		require.NoError(tc.t, err) // ← Добавлена проверка ошибки
		reqBody = bytes.NewBuffer(data)
	}
	// Если body == nil, reqBody остаётся nil — это корректно для GET-запросов

	req := httptest.NewRequest(method, path, reqBody)
	req.Header.Set("Content-Type", "application/json")

	if tc.token != "" && path != "/auth/login" && path != "/auth/register" {
		req.Header.Set("Authorization", "Bearer "+tc.token)
	}

	rr := httptest.NewRecorder()
	tc.router.ServeHTTP(rr, req)

	assert.Equal(tc.t, expectedStatus, rr.Code, "Body: %s", rr.Body.String())
	return rr
}

// ТЕСТЫ АУТЕНТИФИКАЦИИ (3 теста)

// 1. Регистрация + логин
func TestAuth_RegisterAndLogin(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB() // Очищаем перед тестом
	token := tc.registerAndLogin("testuser1", "pass123")
	assert.NotEmpty(t, token)
	assert.Greater(t, len(token), 100)
}

// 2. Неверный пароль → 401
func TestAuth_Login_InvalidPassword(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.registerAndLogin("testuser2", "correctpass")

	resp := tc.doRequest("POST", "/auth/login", map[string]string{
		"username": "testuser2", "password": "wrongpass",
	}, http.StatusUnauthorized)

	var errResp map[string]string
	json.Unmarshal(resp.Body.Bytes(), &errResp)
	assert.Equal(t, "UNAUTHORIZED", errResp["code"])
}

// 3. Доступ без токена → 401
func TestAuth_UnauthorizedAccess(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()

	resp := tc.doRequest("POST", "/cases", map[string]string{
		"name": "test", "priority": "high",
	}, http.StatusUnauthorized)

	var errResp map[string]string
	json.Unmarshal(resp.Body.Bytes(), &errResp)
	assert.Equal(t, "UNAUTHORIZED", errResp["code"])
}

// ТЕСТЫ ТЕСТ-КЕЙСОВ (4 теста)

// 4. Создание с кириллицей
func TestCase_Create(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.token = tc.registerAndLogin("caseuser", "pass123")

	resp := tc.doRequest("POST", "/cases", map[string]string{
		"name": "Проверка входа", "priority": "critical",
		"steps": "1. Открыть\n2. Войти", "expected_result": "Успех",
	}, http.StatusCreated)

	var created map[string]interface{}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	assert.NotEmpty(t, created["id"])
	assert.Equal(t, "Проверка входа", created["name"])
	assert.Equal(t, "active", created["status"])
	tc.caseID = created["id"].(string)
}

// 5. Фильтрация по priority/status
func TestCase_List_WithFilters(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.token = tc.registerAndLogin("filteruser", "pass123")

	tc.doRequest("POST", "/cases", map[string]string{"name": "Low case", "priority": "low"}, http.StatusCreated)
	tc.doRequest("POST", "/cases", map[string]string{"name": "High case", "priority": "high"}, http.StatusCreated)

	resp := tc.doRequest("GET", "/cases?priority=high", nil, http.StatusOK)
	var result map[string]interface{}
	json.Unmarshal(resp.Body.Bytes(), &result)
	items := result["items"].([]interface{})
	assert.Len(t, items, 1)
	assert.Equal(t, "High case", items[0].(map[string]interface{})["name"])
}

// 6. Пагинация (page/limit)
func TestCase_Pagination(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.token = tc.registerAndLogin("pageuser", "pass123")

	for i := 0; i < 5; i++ {
		tc.doRequest("POST", "/cases", map[string]string{
			"name": fmt.Sprintf("Case %d", i), "priority": "medium",
		}, http.StatusCreated)
	}

	resp := tc.doRequest("GET", "/cases?page=1&limit=2", nil, http.StatusOK)
	var result map[string]interface{}
	json.Unmarshal(resp.Body.Bytes(), &result)
	assert.Equal(t, float64(5), result["total"])
	assert.Equal(t, float64(1), result["page"])
	assert.Equal(t, float64(2), result["limit"])
	items := result["items"].([]interface{})
	assert.Len(t, items, 2)
}

// 7. Валидация пустого имени
func TestCase_Create_Validation(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.token = tc.registerAndLogin("valuser", "pass123")

	resp := tc.doRequest("POST", "/cases", map[string]string{
		"name": "", "priority": "high",
	}, http.StatusBadRequest)
	var errResp map[string]string
	json.Unmarshal(resp.Body.Bytes(), &errResp)
	assert.Equal(t, "BAD_REQUEST", errResp["code"])
}

// ТЕСТЫ ТЕСТОВЫХ НАБОРОВ (3 теста)

// 8. Создание набора
func TestSuite_Create(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.token = tc.registerAndLogin("suiteuser", "pass123")

	resp := tc.doRequest("POST", "/suites", map[string]string{
		"name": "Smoke tests", "description": "Basic checks",
	}, http.StatusCreated)

	var created map[string]interface{}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	assert.NotEmpty(t, created["id"])
	assert.Equal(t, "Smoke tests", created["name"])
	tc.suiteID = created["id"].(string)
}

// 9. Связка many-to-many (suite ↔ case)
func TestSuite_AddCase(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.token = tc.registerAndLogin("linkuser", "pass123")

	suiteResp := tc.doRequest("POST", "/suites", map[string]string{"name": "Test Suite"}, http.StatusCreated)
	var suite map[string]interface{}
	json.Unmarshal(suiteResp.Body.Bytes(), &suite)
	suiteID := suite["id"].(string)

	caseResp := tc.doRequest("POST", "/cases", map[string]string{"name": "Linked Case", "priority": "high"}, http.StatusCreated)
	var createdCase map[string]interface{}
	json.Unmarshal(caseResp.Body.Bytes(), &createdCase)
	caseID := createdCase["id"].(string)

	tc.doRequest("POST", fmt.Sprintf("/suites/%s/cases/%s", suiteID, caseID), nil, http.StatusOK)

	resp := tc.doRequest("GET", fmt.Sprintf("/suites/%s/cases", suiteID), nil, http.StatusOK)
	var cases []map[string]interface{}
	json.Unmarshal(resp.Body.Bytes(), &cases)
	assert.Len(t, cases, 1)
	assert.Equal(t, "Linked Case", cases[0]["name"])
}

// 10. Список наборов
func TestSuite_List(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.token = tc.registerAndLogin("listuser", "pass123")

	tc.doRequest("POST", "/suites", map[string]string{"name": "Suite 1"}, http.StatusCreated)
	tc.doRequest("POST", "/suites", map[string]string{"name": "Suite 2"}, http.StatusCreated)

	resp := tc.doRequest("GET", "/suites", nil, http.StatusOK)
	var result map[string]interface{}
	json.Unmarshal(resp.Body.Bytes(), &result)
	items := result["items"].([]interface{})
	assert.GreaterOrEqual(t, len(items), 2)
}

// ТЕСТЫ ПРОГОНОВ И СТАТИСТИКИ (5 тестов)

// 11. Создание прогона из набора
func TestRun_CreateFromSuite(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.token = tc.registerAndLogin("runuser", "pass123")

	suiteResp := tc.doRequest("POST", "/suites", map[string]string{"name": "Run Suite"}, http.StatusCreated)
	var suite map[string]interface{}
	json.Unmarshal(suiteResp.Body.Bytes(), &suite)
	suiteID := suite["id"].(string)

	caseResp := tc.doRequest("POST", "/cases", map[string]string{"name": "Run Case", "priority": "high"}, http.StatusCreated)
	var createdCase map[string]interface{}
	json.Unmarshal(caseResp.Body.Bytes(), &createdCase)
	caseID := createdCase["id"].(string)

	tc.doRequest("POST", fmt.Sprintf("/suites/%s/cases/%s", suiteID, caseID), nil, http.StatusOK)

	resp := tc.doRequest("POST", fmt.Sprintf("/runs?suite_id=%s", suiteID), nil, http.StatusCreated)
	var run map[string]interface{}
	json.Unmarshal(resp.Body.Bytes(), &run)
	assert.NotEmpty(t, run["id"])
	assert.Equal(t, "pending", run["status"])
	tc.runID = run["id"].(string)
}

// 12. Обновление результата (passed/failed/skipped)
func TestRun_UpdateResult(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.token = tc.registerAndLogin("resultuser", "pass123")

	suiteResp := tc.doRequest("POST", "/suites", map[string]string{"name": "Result Suite"}, http.StatusCreated)
	var suite map[string]interface{}
	json.Unmarshal(suiteResp.Body.Bytes(), &suite)
	suiteID := suite["id"].(string)

	caseResp := tc.doRequest("POST", "/cases", map[string]string{"name": "Result Case", "priority": "high"}, http.StatusCreated)
	var createdCase map[string]interface{}
	json.Unmarshal(caseResp.Body.Bytes(), &createdCase)
	caseID := createdCase["id"].(string)

	tc.doRequest("POST", fmt.Sprintf("/suites/%s/cases/%s", suiteID, caseID), nil, http.StatusOK)
	runResp := tc.doRequest("POST", fmt.Sprintf("/runs?suite_id=%s", suiteID), nil, http.StatusCreated)
	var run map[string]interface{}
	json.Unmarshal(runResp.Body.Bytes(), &run)
	runID := run["id"].(string)

	tc.doRequest("POST", fmt.Sprintf("/runs/%s/results/%s", runID, caseID), map[string]string{
		"status": "passed", "comment": "Works!",
	}, http.StatusOK)

	statsResp := tc.doRequest("GET", fmt.Sprintf("/runs/%s/stats", runID), nil, http.StatusOK)
	var stats map[string]interface{}
	json.Unmarshal(statsResp.Body.Bytes(), &stats)
	assert.Equal(t, float64(1), stats["total"])
	assert.Equal(t, float64(1), stats["passed"])
	assert.Equal(t, float64(0), stats["failed"])
}

// 13. Валидация статуса
func TestRun_InvalidStatus(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.token = tc.registerAndLogin("invaliduser", "pass123")

	resp := tc.doRequest("POST", "/runs/fake-run/results/fake-case", map[string]string{
		"status": "invalid_status",
	}, http.StatusBadRequest)

	var errResp map[string]string
	json.Unmarshal(resp.Body.Bytes(), &errResp)
	assert.Equal(t, "BAD_REQUEST", errResp["code"])
}

// 14. Фильтрация прогонов
func TestRun_ListWithFilter(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.token = tc.registerAndLogin("listrunuser", "pass123")

	suiteResp := tc.doRequest("POST", "/suites", map[string]string{"name": "Filter Suite"}, http.StatusCreated)
	var suite map[string]interface{}
	json.Unmarshal(suiteResp.Body.Bytes(), &suite)

	tc.doRequest("POST", fmt.Sprintf("/runs?suite_id=%s", suite["id"]), nil, http.StatusCreated)

	resp := tc.doRequest("GET", "/runs?status=pending", nil, http.StatusOK)
	var result map[string]interface{}
	json.Unmarshal(resp.Body.Bytes(), &result)
	items := result["items"].([]interface{})
	assert.GreaterOrEqual(t, len(items), 1)
}

// 15. Статистика для пустого прогона
func TestRun_Stats_Empty(t *testing.T) {
	tc := setupTest(t)
	tc.cleanDB()
	tc.token = tc.registerAndLogin("emptyuser", "pass123")

	suiteResp := tc.doRequest("POST", "/suites", map[string]string{"name": "Empty Suite"}, http.StatusCreated)
	var suite map[string]interface{}
	json.Unmarshal(suiteResp.Body.Bytes(), &suite)

	runResp := tc.doRequest("POST", fmt.Sprintf("/runs?suite_id=%s", suite["id"]), nil, http.StatusCreated)
	var run map[string]interface{}
	json.Unmarshal(runResp.Body.Bytes(), &run)
	runID := run["id"].(string)

	resp := tc.doRequest("GET", fmt.Sprintf("/runs/%s/stats", runID), nil, http.StatusOK)
	var stats map[string]interface{}
	json.Unmarshal(resp.Body.Bytes(), &stats)
	assert.Equal(t, float64(0), stats["total"])
	assert.Equal(t, float64(0), stats["passed"])
}
