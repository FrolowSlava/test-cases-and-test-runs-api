// ОТВЕТСТВЕННОСТЬ: Обработка HTTP-запросов для тест-кейсов
// ТЗ: Функционал (создание, список, фильтрация), пункт 9 (пагинация)

package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/example/testmanager/internal/domain"
	"github.com/example/testmanager/internal/service"
)

type CaseHandler struct {
	svc *service.CaseService
}

func NewCaseHandler(svc *service.CaseService) *CaseHandler {
	return &CaseHandler{svc: svc}
}

// Create — обработка POST /cases
// ТЗ: Создание тест-кейса (название, шаги, ожидаемый результат, приоритет)
func (h *CaseHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req domain.TestCase
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		domain.WriteError(w, http.StatusBadRequest, domain.ErrBadRequest.Code, domain.ErrBadRequest.Message)
		return
	}

	// === ВАЛИДАЦИЯ (ТЗ: пункт 6) ===
	// Поле name обязательно для заполнения
	if req.Name == "" {
		domain.WriteError(w, http.StatusBadRequest, domain.ErrBadRequest.Code, "name is required")
		return
	}

	c, err := h.svc.Create(r.Context(), &req)
	if err != nil {
		domain.WriteError(w, http.StatusInternalServerError, domain.ErrInternalServer.Code, err.Error())
		return
	}

	// Ответ: 201 Created с данными созданного кейса
	// ТЗ: пункт 7 — единый формат ответов (JSON) + charset=utf-8 для кириллицы
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(c)
}

// List — обработка GET /cases
// ТЗ: пункт 9 (пагинация), фильтрация по статусу и приоритету
func (h *CaseHandler) List(w http.ResponseWriter, r *http.Request) {
	// Извлечение параметров из query string: ?priority=high&status=active&page=1&limit=20
	q := r.URL.Query()
	priority := q.Get("priority")            // Фильтрация по приоритету (ТЗ)
	status := q.Get("status")                // Фильтрация по статусу (ТЗ)
	page, _ := strconv.Atoi(q.Get("page"))   // Пагинация: номер страницы (ТЗ: пункт 9)
	limit, _ := strconv.Atoi(q.Get("limit")) // Пагинация: размер страницы (ТЗ: пункт 9)

	// Преобразуем пустые строки в nil для передачи в сервис (чтобы не фильтровать)
	var pPtr, sPtr *string
	if priority != "" {
		pPtr = &priority
	}
	if status != "" {
		sPtr = &status
	}

	res, err := h.svc.List(r.Context(), pPtr, sPtr, page, limit)
	if err != nil {
		domain.WriteError(w, http.StatusInternalServerError, domain.ErrInternalServer.Code, err.Error())
		return
	}

	// Ответ: пагинированный список кейсов в едином формате
	// ТЗ: пункт 7 (единый формат) + пункт 9 (пагинация)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.Encode(res)
}
