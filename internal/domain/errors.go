// ОТВЕТСТВЕННОСТЬ: Стандартизация ответов об ошибках
// ТЗ: Пункт 7 (единый формат ошибок)

package domain

import (
	"encoding/json"
	"net/http"
)

// APIError — структура для единого формата ошибок (ТЗ: пункт 7)
// Все ошибки возвращаются в формате: {"code":"ERR_CODE","message":"Human readable message"}
type APIError struct {
	Code    string `json:"code"`    // Машинный код ошибки (для программной обработки)
	Message string `json:"message"` // Человекочитаемое описание (для разработчика/пользователя)
}

// Error() реализует интерфейс error для совместимости со стандартной библиотекой
func (e APIError) Error() string {
	return e.Message
}

// WriteError — универсальная функция для отправки ошибок клиенту
// ТЗ: пункт 7 — единый формат ошибок + поддержка кириллицы (charset=utf-8)
func WriteError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8") // Важно для кириллицы
	w.WriteHeader(status)                                             // Сначала статус, потом тело
	// Кодируем ошибку в JSON и отправляем
	json.NewEncoder(w).Encode(APIError{Code: code, Message: msg})
}

// Предопределённые ошибки (переиспользуются во всём приложении)
// ТЗ: пункт 7 — централизованное управление ошибками
var (
	ErrBadRequest     = APIError{Code: "BAD_REQUEST", Message: "Invalid request payload"}
	ErrUnauthorized   = APIError{Code: "UNAUTHORIZED", Message: "Missing or invalid credentials"}
	ErrInvalidToken   = APIError{Code: "INVALID_TOKEN", Message: "Token is invalid or expired"}
	ErrNotFound       = APIError{Code: "NOT_FOUND", Message: "Resource not found"}
	ErrInternalServer = APIError{Code: "INTERNAL_ERROR", Message: "Internal server error"}
)
