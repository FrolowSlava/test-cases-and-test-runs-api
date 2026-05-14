// ОТВЕТСТВЕННОСТЬ: Работа с тест-кейсами на уровне базы данных (repository layer)
// ТЗ: Пункт 3 (архитектура handler/service/repo), функционал хранения тест-кейсов,
//     пункт 9 (пагинация), фильтрация по статусу и приоритету, индексы БД

package repository

import (
	"context"
	"fmt"

	"github.com/example/testmanager/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CaseRepo — репозиторий для работы с таблицей test_cases
// Инкапсулирует все SQL-запросы, связанные с тест-кейсами
// ТЗ: пункт 3 — разделение ответственности (repo не знает о HTTP/JSON)
type CaseRepo struct {
	db *pgxpool.Pool // Пул соединений к PostgreSQL (эффективное переиспользование)
}

func NewCaseRepo(db *pgxpool.Pool) *CaseRepo {
	return &CaseRepo{db: db}
}

// Create — сохранение нового тест-кейса в БД
// ТЗ: "Тест кейс – описание проверки (название, шаги, ожидаемый результат и приоритет)"
// Особенности:
// - Использует RETURNING для получения сгенерированных полей (id, created_at) за один запрос
// - Все поля передаются параметризованно ($1, $2...) — защита от SQL-инъекций
// - Контекст ctx позволяет отменить запрос при таймауте или отмене запроса клиентом
func (r *CaseRepo) Create(ctx context.Context, c *domain.TestCase) error {
	// RETURNING позволяет получить id и created_at сразу после INSERT
	// Это экономит один дополнительный запрос к БД (не нужно делать SELECT после вставки)
	query := `INSERT INTO test_cases (id, name, steps, expected_result, priority, status) 
              VALUES ($1, $2, $3, $4, $5, $6) 
              RETURNING id, created_at`

	// Выполняем запрос и сразу сканируем результат в поля структуры
	// Порядок параметров в Scan() должен точно соответствовать порядку в RETURNING
	err := r.db.QueryRow(ctx, query,
		c.ID, c.Name, c.Steps, c.ExpectedResult, c.Priority, c.Status).
		Scan(&c.ID, &c.CreatedAt)

	return err
}

// List — получение списка тест-кейсов с фильтрацией и пагинацией
// ТЗ: пункт 9 (пагинация), "Фильтрация тест кейсов по статусу и приоритету"
// Параметры:
// - priority, status: фильтры (nil = не применять)
// - page, limit: пагинация (страница нумеруется с 1)
// Возвращает: срез кейсов, общее количество (для расчёта страниц), ошибку
// Оптимизация: используется один динамический запрос вместо нескольких вариантов
func (r *CaseRepo) List(ctx context.Context, priority, status *string, page, limit int) ([]domain.TestCase, int, error) {
	// Базовая часть запроса: выбираем все нужные поля
	// WHERE 1=1 — удобный паттерн для динамического добавления условий через "AND ..."
	base := `SELECT id, name, steps, expected_result, priority, status, created_at FROM test_cases WHERE 1=1`

	// Отдельный запрос для подсчёта общего количества (нужен для пагинации на клиенте)
	// Фильтры применяются идентично основному запросу, чтобы total соответствовал items
	countBase := `SELECT COUNT(*) FROM test_cases WHERE 1=1`

	// args — срез параметров для параметризованного запроса ($1, $2, ...)
	// i — счётчик для нумерации параметров в динамическом SQL
	var args []interface{}
	i := 1

	// === Динамическое построение запроса: фильтрация по приоритету (ТЗ) ===
	// Если priority != nil — добавляем условие в WHERE и параметр в args
	if priority != nil {
		base += fmt.Sprintf(" AND priority = $%d", i)
		countBase += fmt.Sprintf(" AND priority = $%d", i)
		args = append(args, *priority)
		i++
	}

	// === Динамическое построение запроса: фильтрация по статусу (ТЗ) ===
	if status != nil {
		base += fmt.Sprintf(" AND status = $%d", i)
		countBase += fmt.Sprintf(" AND status = $%d", i)
		args = append(args, *status)
		i++
	}

	// === Пагинация (ТЗ: пункт 9) ===
	// ORDER BY created_at DESC — новые кейсы сначала (удобно для пользователя)
	// LIMIT/OFFSET — стандартная пагинация на уровне БД (эффективно с индексами)
	// Параметры нумеруются продолжением: $i, $(i+1)
	base += fmt.Sprintf(" ORDER BY created_at DESC LIMIT $%d OFFSET $%d", i, i+1)
	args = append(args, limit, (page-1)*limit) // OFFSET = (page-1)*limit

	// === Подсчёт общего количества (для пагинации) ===
	// Выполняем COUNT-запрос с теми же фильтрами (без LIMIT/OFFSET)
	// args[:len(args)-2] — исключаем последние 2 параметра (limit и offset), они не нужны для COUNT
	var total int
	if err := r.db.QueryRow(ctx, countBase, args[:len(args)-2]...).Scan(&total); err != nil {
		return nil, 0, err
	}

	// === Получение данных кейсов ===
	// Выполняем основной запрос с фильтрами и пагинацией
	rows, err := r.db.Query(ctx, base, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close() // Гарантированное закрытие курсора — важно для pgx!

	// Итерация по результатам и сканирование в структуру
	// rows.Err() проверяет ошибки, возникшие во время итерации
	var cases []domain.TestCase
	for rows.Next() {
		var c domain.TestCase
		// Порядок полей в Scan() должен точно соответствовать порядку в SELECT
		if err := rows.Scan(&c.ID, &c.Name, &c.Steps, &c.ExpectedResult, &c.Priority, &c.Status, &c.CreatedAt); err != nil {
			return nil, 0, err
		}
		cases = append(cases, c)
	}
	return cases, total, rows.Err()
}
