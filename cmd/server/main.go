// ОТВЕТСТВЕННОСТЬ: Инициализация приложения, настройка сервера, graceful shutdown
// ТЗ: Пункты 1, 8 (Go, Postgres через Docker, таймауты, корректное завершение)

package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres" // Драйвер миграций для Postgres
	_ "github.com/golang-migrate/migrate/v4/source/file"       // Чтение миграций из файлов

	// Внутренние пакеты проекта (архитектура: handler/service/repo)
	"github.com/example/testmanager/internal/api/routes"
	"github.com/example/testmanager/internal/config"
	"github.com/example/testmanager/internal/repository"
	"github.com/example/testmanager/internal/service"
)

func main() {
	// === Загрузка конфигурации из переменных окружения ===
	// Гибкая настройка через env (DB_URL, JWT_SECRET и т.д.)
	cfg := config.Load()
	slog.Info("starting server", "addr", cfg.HTTPAddr)

	// === Настройка контекста с таймаутом для инициализации ===
	// ТЗ: Пункт 8 — таймауты для предотвращения зависаний при старте
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// === Подключение к PostgreSQL (ТЗ: пункт 1) ===
	// pgxpool обеспечивает эффективное управление соединениями
	pool, err := repository.NewPool(ctx, cfg.DBURL)
	if err != nil {
		slog.Error("failed to connect to db", "error", err)
		os.Exit(1)
	}
	defer pool.Close() // Гарантированное закрытие пула при завершении

	// === Применение миграций БД (ТЗ: пункт 2 — миграции SQL обязательны) ===
	// Миграции хранятся в папке migrations/ и применяются автоматически при старте
	m, err := migrate.New("file://migrations", cfg.DBURL)
	if err != nil {
		slog.Error("failed to init migrate", "error", err)
		os.Exit(1)
	}
	// m.Up() применяет все миграции "вверх"; ErrNoChange — нормальная ситуация, если БД уже актуальна
	if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		slog.Error("failed to run migrations", "error", err)
		os.Exit(1)
	}

	// === Инициализация слоёв архитектуры (ТЗ: пункт 3 — handler/service/repo) ===
	// Repository: работа с БД
	caseRepo := repository.NewCaseRepo(pool)
	runRepo := repository.NewRunRepo(pool)

	// Service: бизнес-логика
	caseSvc := service.NewCaseService(caseRepo)
	runSvc := service.NewRunService(runRepo)

	// === Настройка HTTP-роутера ===
	router := chi.NewRouter()
	// routes.Setup регистрирует все эндпоинты и middleware
	routes.Setup(router, cfg.JWTSecret, pool, caseSvc, runSvc)

	// === Настройка HTTP-сервера с таймаутами (ТЗ: пункт 8) ===
	// Таймауты защищают от медленных клиентов и утечек соединений
	srv := &http.Server{
		Addr:         cfg.HTTPAddr,
		Handler:      router,
		ReadTimeout:  cfg.ReadTimeout,  // Макс. время чтения запроса (10с)
		WriteTimeout: cfg.WriteTimeout, // Макс. время отправки ответа (15с)
		IdleTimeout:  cfg.IdleTimeout,  // Макс. время простоя соединения (60с)
	}

	// === Запуск сервера в горутине ===
	// Сервер работает асинхронно, чтобы основной поток мог обрабатывать сигналы
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("http server error", "error", err)
		}
	}()

	// === Graceful shutdown (ТЗ: пункт 8 — корректное завершение работы) ===
	// Подписываемся на сигналы ОС: SIGINT (Ctrl+C) и SIGTERM (docker stop)
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit // Блокируемся, пока не придёт сигнал
	slog.Info("shutting down server...")

	// Создаём контекст с таймаутом 5 секунд для завершения активных запросов
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// srv.Shutdown() плавно останавливает сервер:
	// - Перестаёт принимать новые соединения
	// - Даёт 5 секунд на завершение текущих запросов
	// - Затем принудительно закрывает всё
	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("server forced to shutdown", "error", err)
	}
	slog.Info("server stopped")
}
