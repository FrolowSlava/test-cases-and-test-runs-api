// ОТВЕТСТВЕННОСТЬ: Работа с тестовыми прогонами (runs) на уровне БД (repository layer)
// ТЗ: Функционал ("тест ран – конкретный запуск набора тест кейсов, в котором
//     по каждому тесту фиксируется результат выполнения"), статистика,
//     пункт 9 (пагинация), фильтрация ранов по статусу

package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/example/testmanager/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RunRepo — репозиторий для работы с таблицами test_runs и test_run_results
// Инкапсулирует всю логику создания прогонов, обновления результатов и подсчёта статистики
// ТЗ: пункт 3 — разделение ответственности (repo работает только с БД)
type RunRepo struct {
	db *pgxpool.Pool // Пул соединений к PostgreSQL
}

func NewRunRepo(db *pgxpool.Pool) *RunRepo {
	return &RunRepo{db: db}
}

// CreateFromSuite — создание тестового прогона на основе тестового набора
// ТЗ: "создавать тестовые прогоны" + "фиксировать результаты выполнения"
// Логика (атомарная, в транзакции):
// 1. Создаём запись прогона в test_runs со статусом "pending"
// 2. Получаем все case_id из связующей таблицы test_suite_cases для данного набора
// 3. Для каждого кейса создаём запись в test_run_results со статусом "not_started"
// 4. Коммитим транзакцию — либо всё создалось, либо ничего (консистентность данных)
// Важно: используем транзакцию, чтобы избежать ситуации "прогон создан, но результаты нет"
func (r *RunRepo) CreateFromSuite(ctx context.Context, suiteID string) (*domain.TestRun, error) {
	// === Начало транзакции (ТЗ: атомарность операций) ===
	// Все операции ниже выполняются как единое целое
	// defer tx.Rollback(ctx) гарантирует откат при ошибке или панике
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx) // Безопасный откат: если уже был Commit, это нет-операция

	// === Шаг 1: Создаём запись прогона ===
	// Генерируем уникальный ID для прогона
	// Статус "pending" означает, что прогон создан, но тесты ещё не выполнялись
	runID := uuid.New().String()
	if _, err := tx.Exec(ctx,
		`INSERT INTO test_runs (id, suite_id, status) VALUES ($1, $2, 'pending')`,
		runID, suiteID); err != nil {
		return nil, err
	}

	// === Шаг 2: Получаем все кейсы из набора ===
	// Запрос к связующей таблице many-to-many: какие кейсы входят в этот набор
	// Результат: срез caseIDs для последующего копирования в результаты прогона
	var caseIDs []string
	rows, err := tx.Query(ctx,
		`SELECT case_id FROM test_suite_cases WHERE suite_id = $1`, suiteID)
	if err != nil {
		return nil, err
	}

	// Итерация по результатам запроса
	// Важно: закрываем rows явно перед коммитом (избегаем "conn busy" в pgx)
	for rows.Next() {
		var caseID string
		if err := rows.Scan(&caseID); err != nil {
			rows.Close()
			return nil, err
		}
		caseIDs = append(caseIDs, caseID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close() // Явное закрытие курсора — обязательно для pgx перед коммитом!

	// === Шаг 3: Создаём записи результатов для каждого кейса ===
	// Каждый кейс из набора копируется в test_run_results с начальным статусом "not_started"
	// Это реализует требование ТЗ: "по каждому тесту фиксируется результат выполнения"
	// Даже если тест ещё не запускался, запись существует — это позволяет отслеживать прогресс
	for _, caseID := range caseIDs {
		if _, err := tx.Exec(ctx,
			`INSERT INTO test_run_results (id, run_id, case_id, status) 
			 VALUES ($1, $2, $3, 'not_started')`,
			uuid.New().String(), runID, caseID); err != nil {
			return nil, err
		}
	}

	// === Шаг 4: Фиксация транзакции ===
	// Если все операции успешны — коммитим изменения
	// Если где-то была ошибка — defer tx.Rollback() откатит всё назад
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	// Возвращаем созданный прогон (без результатов — их можно получить отдельно)
	// CreatedAt заполняется временем на стороне приложения (можно использовать NOW() в БД)
	return &domain.TestRun{
		ID: runID, SuiteID: suiteID, Status: domain.RunPending, CreatedAt: time.Now()}, nil
}

// UpdateResult — обновление результата выполнения конкретного теста в прогоне
// ТЗ: "фиксировать результаты выполнения" (статус: passed/failed/skipped + комментарий)
// Логика:
// 1. Обновляем статус, комментарий и время выполнения (executed_at = NOW())
// 2. Проверяем, что запись найдена (если нет — возвращаем ошибку)
// Важно: валидация допустимых статусов происходит на уровне сервиса, здесь — только запись в БД
func (r *RunRepo) UpdateResult(ctx context.Context, runID, caseID, status, comment string) error {
	// Параметризованный UPDATE-запрос (защита от SQL-инъекций)
	// executed_at = NOW() — время фиксируется на стороне БД для точности
	q := `UPDATE test_run_results 
		  SET status = $1, comment = $2, executed_at = NOW() 
		  WHERE run_id = $3 AND case_id = $4`

	res, err := r.db.Exec(ctx, q, status, comment, runID, caseID)
	if err != nil {
		return err
	}

	// Если ни одна строка не обновлена — значит, такой пары run_id/case_id не существует
	// Это помогает отлавливать ошибки на уровне логики (несуществующий прогон или кейс)
	if res.RowsAffected() == 0 {
		return fmt.Errorf("result not found")
	}
	return nil
}

// GetStats — получение агрегированной статистики по прогону
// ТЗ: "показывать статистику: сколько тестов прошло, сколько упало и сколько пропущено"
// Оптимизация: используется PostgreSQL-специфичный синтаксис COUNT(*) FILTER (WHERE ...)
// Все подсчёты выполняются одним запросом на стороне БД (быстрее, чем в коде на Go)
func (r *RunRepo) GetStats(ctx context.Context, runID string) (*domain.RunStats, error) {
	// Эффективный запрос с агрегацией на уровне БД
	// Фильтр status != 'not_started' для total: считаем только начатые тесты
	// Все параметры передаются через $1 — защита от SQL-инъекций
	q := `SELECT 
			COUNT(*) FILTER (WHERE status != 'not_started') as total,
			COUNT(*) FILTER (WHERE status = 'passed') as passed,
			COUNT(*) FILTER (WHERE status = 'failed') as failed,
			COUNT(*) FILTER (WHERE status = 'skipped') as skipped
		  FROM test_run_results 
		  WHERE run_id = $1`

	var stats domain.RunStats
	// Сканируем результаты агрегации напрямую в поля структуры
	// Порядок в Scan() должен соответствовать порядку в SELECT
	err := r.db.QueryRow(ctx, q, runID).Scan(&stats.Total, &stats.Passed, &stats.Failed, &stats.Skipped)
	return &stats, err
}

// ListByStatus — получение списка прогонов с фильтрацией по статусу и пагинацией
// ТЗ: пункт 9 (пагинация), "Фильтрация тест ранов по статусу"
// Параметры:
// - status: фильтр по статусу прогона (nil = все статусы)
// - page, limit: пагинация (страница нумеруется с 1)
// Возвращает: срез прогонов, общее количество, ошибку
// Оптимизация: динамическое построение запроса + индексы в БД
func (r *RunRepo) ListByStatus(ctx context.Context, status *string, page, limit int) ([]domain.TestRun, int, error) {
	// Базовый запрос: выбираем нужные поля из test_runs
	// WHERE 1=1 — удобный паттерн для добавления условий через "AND ..."
	base := `SELECT id, suite_id, status, created_at FROM test_runs WHERE 1=1`
	countBase := `SELECT COUNT(*) FROM test_runs WHERE 1=1`

	var args []interface{} // Параметры для параметризованного запроса ($1, $2...)
	i := 1                 // Счётчик для нумерации параметров

	// === Динамическая фильтрация по статусу (ТЗ) ===
	// Если статус указан — добавляем условие в WHERE и параметр в args
	if status != nil {
		base += fmt.Sprintf(" AND status = $%d", i)
		countBase += fmt.Sprintf(" AND status = $%d", i)
		args = append(args, *status)
		i++
	}

	// === Пагинация (ТЗ: пункт 9) ===
	// ORDER BY created_at DESC — новые прогоны сначала
	// LIMIT/OFFSET — стандартная пагинация на уровне БД
	// Параметры продолжают нумерацию: $i, $(i+1)
	base += fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d OFFSET $%d", i, i+1)
	args = append(args, limit, (page-1)*limit) // OFFSET = (page-1)*limit

	// === Подсчёт общего количества (для пагинации на клиенте) ===
	// Выполняем COUNT с теми же фильтрами, но без LIMIT/OFFSET
	// args[:len(args)-2] — исключаем limit и offset, они не нужны для COUNT
	var total int
	if err := r.db.QueryRow(ctx, countBase, args[:len(args)-2]...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// === Получение данных прогонов ===
	// Выполняем основной запрос с фильтрами и пагинацией
	rows, err := r.db.Query(ctx, base, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close() // Гарантированное закрытие курсора

	// Итерация и сканирование результатов в структуру
	// Порядок полей в Scan() должен соответствовать порядку в SELECT
	var runs []domain.TestRun
	for rows.Next() {
		var run domain.TestRun
		if err := rows.Scan(&run.ID, &run.SuiteID, &run.Status, &run.CreatedAt); err != nil {
			return nil, 0, err
		}
		runs = append(runs, run)
	}
	return runs, total, rows.Err()
}
