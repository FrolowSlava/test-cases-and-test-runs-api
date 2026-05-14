// ОТВЕТСТВЕННОСТЬ: Обработка HTTP-запросов для тестовых наборов (suites)
// ТЗ: Функционал ("тестовый набор – группа тест кейсов, объединенных по смыслу"),
//     связь many-to-many между наборами и кейсами

package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/example/testmanager/internal/domain"
	"github.com/example/testmanager/internal/service"
	"github.com/go-chi/chi/v5"
)

type SuiteHandler struct {
	svc *service.SuiteService
}

func NewSuiteHandler(svc *service.SuiteService) *SuiteHandler {
	return &SuiteHandler{svc: svc}
}

// Create — обработка POST /suites
// ТЗ: "Тестовый набор – группа тест кейсов, объединенных по смыслу"
// Логика:
// 1. Парсим тело запроса: {"name":"Smoke tests","description":"..."}
// 2. Валидируем обязательное поле name (ТЗ: пункт 6 — валидация)
// 3. Создаём набор через сервис (генерация UUID, сохранение в БД)
// 4. Возвращаем 201 Created с данными созданного набора
func (h *SuiteHandler) Create(w http.ResponseWriter, r *http.Request) {
	// Структура для парсинга входящего JSON
	// Используем анонимную структуру, так как поля специфичны для этого эндпоинта
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}

	// Парсинг + валидация в одном условии (ТЗ: пункт 6)
	// Если JSON невалидный ИЛИ имя пустое — возвращаем 400 Bad Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" {
		domain.WriteError(w, http.StatusBadRequest, domain.ErrBadRequest.Code, "name is required")
		return
	}

	// Делегирование бизнес-логики в сервис
	// Сервис генерирует UUID и сохраняет набор в БД
	suite, err := h.svc.Create(r.Context(), req.Name, req.Description)
	if err != nil {
		domain.WriteError(w, http.StatusInternalServerError, domain.ErrInternalServer.Code, err.Error())
		return
	}

	// Ответ: 201 Created с данными набора
	// ТЗ: пункт 7 (единый формат) + charset=utf-8 для поддержки кириллицы
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false) // Отключаем экранирование \u041f → П
	enc.Encode(suite)
}

// List — обработка GET /suites[?page=<n>][&limit=<n>]
// ТЗ: пункт 9 (пагинация для списков)
// Возвращает пагинированный список всех тестовых наборов
func (h *SuiteHandler) List(w http.ResponseWriter, r *http.Request) {
	// Извлечение параметров пагинации из query string
	// Если параметры не указаны — strconv.Atoi вернёт 0, сервис применит дефолты
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	// Запрос списка через сервис с пагинацией
	// Сервис валидирует лимиты (1..100) и применяет дефолт page=1, limit=20
	res, err := h.svc.List(r.Context(), page, limit)
	if err != nil {
		domain.WriteError(w, http.StatusInternalServerError, domain.ErrInternalServer.Code, err.Error())
		return
	}

	// Ответ: пагинированный список в едином формате
	// Пример: {"items":[...],"total":5,"page":1,"limit":20}
	// ТЗ: пункт 7 (единый формат) + пункт 9 (пагинация)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(res)
}

// AddCase — обработка POST /suites/{suite_id}/cases/{case_id}
// ТЗ: "объединять их в тестовые наборы" — реализация связи many-to-many
// Логика:
// 1. Извлекаем ID набора и кейса из path-параметров
// 2. Валидируем наличие обоих ID
// 3. Создаём запись в связующей таблице test_suite_cases
// 4. Возвращаем 200 OK (тело пустое — стандарт для успешной связи)
func (h *SuiteHandler) AddCase(w http.ResponseWriter, r *http.Request) {
	// Извлечение параметров из URL: /suites/{suite_id}/cases/{case_id}
	// chi.URLParam — метод роутера chi/v5 для получения path-параметров
	suiteID := chi.URLParam(r, "suite_id")
	caseID := chi.URLParam(r, "case_id")

	// Попытка добавить связь через сервис
	// Сервис проверяет существование suite_id и case_id в БД
	// ON CONFLICT DO NOTHING в SQL предотвращает дубликаты связей
	if err := h.svc.AddCase(r.Context(), suiteID, caseID); err != nil {
		domain.WriteError(w, http.StatusBadRequest, domain.ErrBadRequest.Code, err.Error())
		return
	}

	// Ответ: 200 OK, тело пустое
	// Это стандартная практика для операций, которые не возвращают данные
	// ТЗ: пункт 7 — единый формат (отсутствие тела при успехе — допустимо)
	w.WriteHeader(http.StatusOK)
}

// GetCases — обработка GET /suites/{suite_id}/cases
// ТЗ: получение всех тест-кейсов, входящих в конкретный набор
// Возвращает список кейсов с полными данными (шаги, приоритет, статус)
func (h *SuiteHandler) GetCases(w http.ResponseWriter, r *http.Request) {
	// Извлечение ID набора из path-параметра
	suiteID := chi.URLParam(r, "suite_id")

	// Запрос кейсов набора через сервис
	// В БД выполняется JOIN: test_cases ↔ test_suite_cases ↔ test_suites
	cases, err := h.svc.GetCases(r.Context(), suiteID)
	if err != nil {
		domain.WriteError(w, http.StatusInternalServerError, domain.ErrInternalServer.Code, err.Error())
		return
	}

	// Ответ: массив тест-кейсов в формате JSON
	// Пример: [{"id":"...","name":"Проверка входа","priority":"high",...}, ...]
	// ТЗ: пункт 7 (единый формат) + поддержка кириллицы
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(cases)
}
