// ОТВЕТСТВЕННОСТЬ: Определение структур данных (domain layer)
// ТЗ: Функциональные сущности (тест-кейс, набор, прогон, результат)

package domain

import "time"

// === Константы для валидации (ТЗ: проверка допустимых значений) ===

// Priority — приоритет тест-кейса (ТЗ: "приоритет" в описании тест-кейса)
type Priority string

const (
	PriorityLow      Priority = "low"
	PriorityMedium   Priority = "medium"
	PriorityHigh     Priority = "high"
	PriorityCritical Priority = "critical"
)

// CaseStatus — статус тест-кейса (активен, черновик, устарел)
type CaseStatus string

const (
	CaseDraft      CaseStatus = "draft"
	CaseActive     CaseStatus = "active"
	CaseDeprecated CaseStatus = "deprecated"
)

// RunStatus — статус тестового прогона
type RunStatus string

const (
	RunPending    RunStatus = "pending"     // Ожидает запуска
	RunInProgress RunStatus = "in_progress" // Выполняется
	RunCompleted  RunStatus = "completed"   // Завершён
)

// ResultStatus — результат выполнения теста (ТЗ: "сколько тестов прошло, сколько упало и сколько пропущено")
type ResultStatus string

const (
	ResultNotStarted ResultStatus = "not_started"
	ResultPassed     ResultStatus = "passed"  // Тест прошёл
	ResultFailed     ResultStatus = "failed"  // Тест упал
	ResultSkipped    ResultStatus = "skipped" // Тест пропущен
)

// === Основные сущности (ТЗ: описание данных) ===

// TestCase — тест-кейс (ТЗ: "описание проверки: название, шаги, ожидаемый результат и приоритет")
type TestCase struct {
	ID             string     `json:"id" db:"id"`                                     // UUID, генерируется при создании
	Name           string     `json:"name" db:"name"`                                 // Название проверки (обязательно)
	Steps          string     `json:"steps,omitempty" db:"steps"`                     // Пошаговая инструкция (опционально)
	ExpectedResult string     `json:"expected_result,omitempty" db:"expected_result"` // Ожидаемый результат
	Priority       Priority   `json:"priority" db:"priority"`                         // Приоритет (low/medium/high/critical)
	Status         CaseStatus `json:"status" db:"status"`                             // Статус кейса (draft/active/deprecated)
	CreatedAt      time.Time  `json:"created_at" db:"created_at"`                     // Время создания (авто)
}

// TestRun — тестовый прогон (ТЗ: "конкретный запуск набора тест кейсов")
type TestRun struct {
	ID        string    `json:"id" db:"id"`                 // UUID прогона
	SuiteID   string    `json:"suite_id" db:"suite_id"`     // ID набора, из которого создан прогон
	Status    RunStatus `json:"status" db:"status"`         // Статус выполнения (pending/in_progress/completed)
	CreatedAt time.Time `json:"created_at" db:"created_at"` // Время создания
}

// RunStats — статистика прогона (ТЗ: "показывать статистику: сколько тестов прошло, сколько упало и сколько пропущено")
type RunStats struct {
	Total   int `json:"total"`   // Всего тестов (исключая not_started)
	Passed  int `json:"passed"`  // Успешно пройденных
	Failed  int `json:"failed"`  // Упавших
	Skipped int `json:"skipped"` // Пропущенных
}

// PaginatedResponse[T] — универсальная обёртка для пагинированных ответов (ТЗ: пункт 9)
// Позволяет возвращать списки с метаданными: total, page, limit
type PaginatedResponse[T any] struct {
	Items []T `json:"items"` // Список элементов (кейсов, наборов, прогонов)
	Total int `json:"total"` // Общее количество элементов (для расчёта страниц)
	Page  int `json:"page"`  // Текущая страница
	Limit int `json:"limit"` // Элементов на странице
}
