// ОТВЕТСТВЕННОСТЬ: Обработка HTTP-запросов для тестовых прогонов (runs)
// ТЗ: Функционал (создание прогона, обновление результата, статистика),
//     пункт 9 (пагинация), фильтрация ранов по статусу

package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/example/testmanager/internal/domain"
	"github.com/example/testmanager/internal/service"
)

type RunHandler struct {
	svc *service.RunService
}

func NewRunHandler(svc *service.RunService) *RunHandler {
	return &RunHandler{svc: svc}
}

// Create — обработка POST /runs?suite_id=<uuid>
// ТЗ: "создавать тестовые прогоны" — запуск набора тестов с копированием кейсов
// Логика:
// 1. Извлекаем suite_id из query-параметров
// 2. Валидируем наличие параметра
// 3. Вызываем сервис для создания прогона (транзакция: run + результаты)
// 4. Возвращаем 201 Created с данными созданного прогона
func (h *RunHandler) Create(w http.ResponseWriter, r *http.Request) {
	// Извлечение параметра suite_id из URL: /runs?suite_id=abc-123
	suiteID := r.URL.Query().Get("suite_id")

	// Валидация обязательного параметра (ТЗ: пункт 6 — валидация входных данных)
	if suiteID == "" {
		domain.WriteError(w, http.StatusBadRequest, domain.ErrBadRequest.Code, "suite_id query param is required")
		return
	}

	// Делегирование бизнес-логики в сервис
	// Сервис создаёт прогон и копирует все кейсы из набора в таблицу результатов
	run, err := h.svc.CreateFromSuite(r.Context(), suiteID)
	if err != nil {
		domain.WriteError(w, http.StatusInternalServerError, domain.ErrInternalServer.Code, err.Error())
		return
	}

	// Ответ: 201 Created с данными прогона
	// ТЗ: пункт 7 (единый формат) + charset=utf-8 для кириллицы
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false) // Отключаем экранирование для корректного JSON
	enc.Encode(run)
}

// UpdateResult — обработка POST /runs/{run_id}/results/{case_id}
// ТЗ: "фиксировать результаты выполнения" — обновление статуса теста
// Допустимые статусы: passed, failed, skipped (валидация в сервисе)
func (h *RunHandler) UpdateResult(w http.ResponseWriter, r *http.Request) {
	// Извлечение ID из path-параметров (chi router): /runs/{run_id}/results/{case_id}
	runID := r.PathValue("run_id")
	caseID := r.PathValue("case_id")

	// Парсинг тела запроса: {"status":"passed","comment":"OK"}
	var req struct {
		Status  string `json:"status"`
		Comment string `json:"comment"`
	}

	// Валидация: статус обязателен (ТЗ: пункт 6)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Status == "" {
		domain.WriteError(w, http.StatusBadRequest, domain.ErrBadRequest.Code, "status is required")
		return
	}

	// Обновление результата в БД через сервис
	// Сервис дополнительно валидирует допустимые значения статуса
	if err := h.svc.UpdateResult(r.Context(), runID, caseID, req.Status, req.Comment); err != nil {
		domain.WriteError(w, http.StatusBadRequest, domain.ErrBadRequest.Code, err.Error())
		return
	}

	// Ответ: 200 OK, тело пустое (стандарт для успешного обновления)
	// ТЗ: пункт 7 — единый формат ответов
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
}

// GetStats — обработка GET /runs/{run_id}/stats
// ТЗ: "показывать статистику: сколько тестов прошло, сколько упало и сколько пропущено"
// Возвращает агрегированные данные: total/passed/failed/skipped
func (h *RunHandler) GetStats(w http.ResponseWriter, r *http.Request) {
	// Извлечение ID прогона из path-параметров
	runID := r.PathValue("run_id")

	// Запрос статистики через сервис
	// В БД используется эффективный запрос с COUNT(*) FILTER (WHERE ...)
	stats, err := h.svc.GetStats(r.Context(), runID)
	if err != nil {
		domain.WriteError(w, http.StatusInternalServerError, domain.ErrInternalServer.Code, err.Error())
		return
	}

	// Ответ: объект статистики в формате JSON
	// Пример: {"total":10,"passed":7,"failed":2,"skipped":1}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(stats)
}

// List — обработка GET /runs[?status=<status>][&page=<n>][&limit=<n>]
// ТЗ: пункт 9 (пагинация), "Фильтрация тест ранов по статусу"
// Поддерживаемые параметры:
// - status: фильтрация по статусу прогона (pending/in_progress/completed)
// - page, limit: пагинация результатов (по умолчанию: page=1, limit=20)
func (h *RunHandler) List(w http.ResponseWriter, r *http.Request) {
	// Извлечение параметров из query string
	q := r.URL.Query()
	status := q.Get("status")                // Фильтрация по статусу (ТЗ)
	page, _ := strconv.Atoi(q.Get("page"))   // Пагинация (ТЗ: пункт 9)
	limit, _ := strconv.Atoi(q.Get("limit")) // Пагинация (ТЗ: пункт 9)

	// Преобразуем пустой статус в nil для передачи в сервис
	// Это позволяет не применять фильтр, если параметр не указан
	var sPtr *string
	if status != "" {
		sPtr = &status
	}

	// Запрос пагинированного списка через сервис
	// Сервис применяет валидацию лимитов (1..100) и дефолтные значения
	res, err := h.svc.ListRuns(r.Context(), sPtr, page, limit)
	if err != nil {
		domain.WriteError(w, http.StatusInternalServerError, domain.ErrInternalServer.Code, err.Error())
		return
	}

	// Ответ: пагинированный список в едином формате
	// Пример: {"items":[...],"total":42,"page":1,"limit":20}
	// ТЗ: пункт 7 (единый формат) + пункт 9 (пагинация)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(res)
}
