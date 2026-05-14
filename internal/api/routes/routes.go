// ОТВЕТСТВЕННОСТЬ: Регистрация всех маршрутов и middleware
// ТЗ: Архитектура (пункт 3), функциональные эндпоинты

package routes

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/example/testmanager/internal/api/handlers"
	"github.com/example/testmanager/internal/api/middleware"
	"github.com/example/testmanager/internal/repository"
	"github.com/example/testmanager/internal/service"
)

// Setup настраивает все маршруты приложения
// Принимает: jwtSecret, pool (для репозиториев), и готовые сервисы
// ТЗ: пункт 3 — архитектура handler/service/repo
func Setup(r *chi.Mux, jwtSecret string, pool *pgxpool.Pool, caseSvc *service.CaseService, runSvc *service.RunService) {
	// === Глобальные middleware (ТЗ: пункт 10) ===
	// Применяются ко ВСЕМ запросам, включая публичные
	r.Use(middleware.RequestID) // Добавляет X-Request-ID
	r.Use(middleware.Logger)    // Логирует запросы
	r.Use(middleware.Recover)   // Защищает от паник
	r.Use(middleware.CORS)

	// === Инициализация зависимостей (ТЗ: пункт 3 — архитектура) ===
	// Auth
	userRepo := repository.NewUserRepo(pool)              // Repository layer
	authH := handlers.NewAuthHandler(userRepo, jwtSecret) // Handler layer

	// Suites (тестовые наборы)
	suiteRepo := repository.NewSuiteRepo(pool)
	suiteSvc := service.NewSuiteService(suiteRepo) // Service layer
	suiteH := handlers.NewSuiteHandler(suiteSvc)

	// === ПУБЛИЧНЫЕ МАРШРУТЫ (без аутентификации) ===

	// Health check — для мониторинга (Kubernetes, load balancer)
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Аутентификация — регистрация и логин (ТЗ: функционал)
	r.Post("/auth/register", authH.Register)
	r.Post("/auth/login", authH.Login)

	// === ЗАЩИЩЁННЫЕ МАРШРУТЫ (требуется JWT) ===
	// Все маршруты внутри r.Group() требуют валидный JWT-токен (middleware.JWTAuth)
	r.Group(func(r chi.Router) {
		r.Use(middleware.JWTAuth(jwtSecret)) // ТЗ: пункт 5 — JWT аутентификация

		// --- Тест-кейсы (ТЗ: функционал) ---
		caseH := handlers.NewCaseHandler(caseSvc)
		r.Route("/cases", func(r chi.Router) {
			r.Post("/", caseH.Create) // Создать тест-кейс
			// GET /cases поддерживает фильтрацию и пагинацию (ТЗ: пункты 9, фильтрация)
			// Пример: /cases?priority=high&status=active&page=1&limit=20
			r.Get("/", caseH.List)
		})

		// --- Тестовые наборы / Suites (ТЗ: функционал) ---
		// Группа тест-кейсов, объединённых по смыслу
		r.Route("/suites", func(r chi.Router) {
			r.Post("/", suiteH.Create) // Создать набор
			r.Get("/", suiteH.List)    // Список наборов
			// Связь many-to-many: добавить кейс в набор
			// ТЗ: "объединять их в тестовые наборы"
			r.Post("/{suite_id}/cases/{case_id}", suiteH.AddCase)
			// Получить все кейсы, входящие в набор
			r.Get("/{suite_id}/cases", suiteH.GetCases)
		})

		// --- Тестовые прогоны / Runs (ТЗ: функционал) ---
		// Конкретный запуск набора тестов с фиксацией результатов
		runH := handlers.NewRunHandler(runSvc)
		r.Route("/runs", func(r chi.Router) {
			// Создать прогон из набора: копирует кейсы из suite в run
			// ТЗ: "создавать тестовые прогоны"
			// Пример: POST /runs?suite_id=<uuid>
			r.Post("/", runH.Create)

			// Список прогонов с фильтрацией по статусу (ТЗ: "Фильтрация тест ранов по статусу")
			// Пример: /runs?status=completed
			r.Get("/", runH.List)

			// Статистика прогона: total/passed/failed/skipped
			// ТЗ: "показывать статистику: сколько тестов прошло, сколько упало и сколько пропущено"
			// Пример: GET /runs/<uuid>/stats → {"total":10,"passed":8,"failed":1,"skipped":1}
			r.Get("/{run_id}/stats", runH.GetStats)

			// Обновить результат выполнения конкретного теста в прогоне
			// ТЗ: "фиксировать результаты выполнения"
			// Пример: POST /runs/<run_id>/results/<case_id> {"status":"passed","comment":"OK"}
			r.Post("/{run_id}/results/{case_id}", runH.UpdateResult)
		})
	})
}
