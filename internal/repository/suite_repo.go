// ОТВЕТСТВЕННОСТЬ: Работа с тестовыми наборами (suites) на уровне БД (repository layer)
// ТЗ: Функционал ("тестовый набор – группа тест кейсов, объединенных по смыслу"),
//     связь many-to-many между наборами и кейсами, пагинация списков

package repository

import (
	"context"
	"time"

	"github.com/example/testmanager/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SuiteRepo — репозиторий для работы с таблицами test_suites и test_suite_cases
// Инкапсулирует всю логику создания наборов, управления связями и получения состава
// ТЗ: пункт 3 — разделение ответственности (repo работает только с БД)
type SuiteRepo struct {
	db *pgxpool.Pool // Пул соединений к PostgreSQL (эффективное переиспользование)
}

func NewSuiteRepo(db *pgxpool.Pool) *SuiteRepo {
	return &SuiteRepo{db: db}
}

// TestSuite — структура для представления тестового набора
// Используется только внутри repository layer (не экспортируется в domain)
// ТЗ: "Тестовый набор – группа тест кейсов, объединенных по смыслу"
type TestSuite struct {
	ID          string    `json:"id" db:"id"`                             // UUID, генерируется при создании
	Name        string    `json:"name" db:"name"`                         // Название набора (обязательно)
	Description string    `json:"description,omitempty" db:"description"` // Описание (опционально)
	CreatedAt   time.Time `json:"created_at" db:"created_at"`             // Время создания (авто)
}

// Create — сохранение нового тестового набора в БД
// ТЗ: "Тестовый набор – группа тест кейсов, объединенных по смыслу"
// Логика:
// 1. Генерируем уникальный UUID для набора
// 2. Вставляем запись в test_cases с параметризованным запросом (защита от SQL-инъекций)
// 3. Используем RETURNING для получения created_at за один запрос (оптимизация)
// 4. Возвращаем созданную структуру с заполненными полями
func (r *SuiteRepo) Create(ctx context.Context, name, description string) (*TestSuite, error) {
	// Генерация уникального идентификатора (UUID v4)
	id := uuid.New().String()

	// Параметризованный INSERT с RETURNING:
	// - $1, $2, $3 — защита от SQL-инъекций
	// - RETURNING id, created_at — получаем сгенерированные поля сразу
	// Это экономит один дополнительный SELECT после вставки
	query := `INSERT INTO test_suites (id, name, description) 
	          VALUES ($1, $2, $3) 
	          RETURNING id, created_at`

	// Инициализируем структуру для возврата
	// Scan() заполнит ID и CreatedAt значениями из БД
	suite := &TestSuite{ID: id, Name: name, Description: description}
	err := r.db.QueryRow(ctx, query, id, name, description).Scan(&suite.ID, &suite.CreatedAt)
	return suite, err
}

// List — получение списка тестовых наборов с пагинацией
// ТЗ: пункт 9 (пагинация для списков)
// Логика:
// 1. Выполняем COUNT(*) для получения общего количества (нужно для пагинации на клиенте)
// 2. Выполняем основной запрос с ORDER BY created_at DESC + LIMIT/OFFSET
// 3. Возвращаем срез наборов и метаданные пагинации
// Оптимизация: индекс idx_test_suites_created ускоряет сортировку и пагинацию
func (r *SuiteRepo) List(ctx context.Context, page, limit int) ([]TestSuite, int, error) {
	// Базовый запрос: выбираем все нужные поля, сортируем по новизне
	// Сортировка created_at DESC — удобна для пользователя: новые наборы сверху
	base := `SELECT id, name, description, created_at FROM test_suites ORDER BY created_at DESC`

	// Отдельный запрос для подсчёта общего количества (без LIMIT/OFFSET)
	// Это значение используется клиентом для расчёта количества страниц
	countBase := `SELECT COUNT(*) FROM test_suites`

	// === Шаг 1: Подсчёт общего количества ===
	// Выполняем COUNT-запрос для пагинации
	var total int
	if err := r.db.QueryRow(ctx, countBase).Scan(&total); err != nil {
		return nil, 0, err
	}

	// === Шаг 2: Добавляем пагинацию (ТЗ: пункт 9) ===
	// LIMIT $1 — количество элементов на странице
	// OFFSET $2 — пропуск элементов: (page-1)*limit
	// Пример: page=2, limit=20 → OFFSET=20 (пропускаем первые 20, берём следующие 20)
	base += " LIMIT $1 OFFSET $2"
	rows, err := r.db.Query(ctx, base, limit, (page-1)*limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close() // Гарантированное закрытие курсора — важно для pgx!

	// === Шаг 3: Сбор результатов ===
	// Итерация по строкам и сканирование в структуру
	// Порядок полей в Scan() должен точно соответствовать порядку в SELECT
	var suites []TestSuite
	for rows.Next() {
		var s TestSuite
		if err := rows.Scan(&s.ID, &s.Name, &s.Description, &s.CreatedAt); err != nil {
			return nil, 0, err
		}
		suites = append(suites, s)
	}
	return suites, total, rows.Err()
}

// AddCase — добавление тест-кейса в набор (связь many-to-many)
// ТЗ: "объединять их в тестовые наборы" — реализация связи между сущностями
// Логика:
// 1. Вставляем пару (suite_id, case_id) в связующую таблицу test_suite_cases
// 2. Используем ON CONFLICT DO NOTHING для идемпотентности (повторный вызов не вызовет ошибку)
// 3. Возвращаем ошибку только если произошла реальная проблема с БД
// Важно: внешние ключи (FOREIGN KEY) гарантируют, что suite_id и case_id существуют
func (r *SuiteRepo) AddCase(ctx context.Context, suiteID, caseID string) error {
	// INSERT в связующую таблицу many-to-many
	// ON CONFLICT DO NOTHING — если связь уже существует, запрос просто игнорируется
	// Это делает операцию идемпотентной: можно вызывать многократно без ошибок
	_, err := r.db.Exec(ctx,
		`INSERT INTO test_suite_cases (suite_id, case_id) 
		 VALUES ($1, $2) 
		 ON CONFLICT DO NOTHING`,
		suiteID, caseID)
	return err
}

// GetCases — получение всех тест-кейсов, входящих в указанный набор
// ТЗ: возможность просмотреть состав тестового набора
// Логика:
// 1. Выполняем JOIN между test_cases и test_suite_cases по case_id
// 2. Фильтруем по suite_id, чтобы получить только кейсы нужного набора
// 3. Возвращаем полные данные кейсов (шаги, приоритет, статус)
// Оптимизация: индекс на test_suite_cases(suite_id, case_id) ускоряет JOIN
func (r *SuiteRepo) GetCases(ctx context.Context, suiteID string) ([]domain.TestCase, error) {
	// JOIN-запрос для получения кейсов набора:
	// - tc — алиас для test_cases (основная таблица с данными кейсов)
	// - tsc — алиас для test_suite_cases (связующая таблица)
	// - WHERE tsc.suite_id = $1 — фильтр по конкретному набору
	// Результат: полные данные кейсов, входящих в указанный набор
	query := `SELECT tc.id, tc.name, tc.steps, tc.expected_result, tc.priority, tc.status, tc.created_at
	          FROM test_cases tc
	          JOIN test_suite_cases tsc ON tc.id = tsc.case_id
	          WHERE tsc.suite_id = $1`

	rows, err := r.db.Query(ctx, query, suiteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// Сбор результатов в срез доменных моделей
	// domain.TestCase используется, потому что хендлерам нужны именно эти данные
	// (репозиторий возвращает "сырые" данные, сервис/хендлер их форматируют)
	var cases []domain.TestCase
	for rows.Next() {
		var c domain.TestCase
		// Порядок полей в Scan() должен точно соответствовать порядку в SELECT
		if err := rows.Scan(&c.ID, &c.Name, &c.Steps, &c.ExpectedResult, &c.Priority, &c.Status, &c.CreatedAt); err != nil {
			return nil, err
		}
		cases = append(cases, c)
	}
	return cases, rows.Err()
}
