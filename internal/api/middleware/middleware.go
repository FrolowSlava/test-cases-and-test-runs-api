// ОТВЕТСТВЕННОСТЬ: Middleware для обработки запросов
// ТЗ: Пункт 10 (request_id, логгирование, recover), пункт 5 (JWT аутентификация)

package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/example/testmanager/internal/domain"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type contextKey string

const UserIDKey contextKey = "user_id"

// RequestID — добавляет уникальный ID каждому запросу для трассировки
// ТЗ: пункт 10 (промежуточный слой: request_id)
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := uuid.New().String()          // Генерируем UUID v4
		w.Header().Set("X-Request-ID", id) // Возвращаем клиенту для удобства отладки
		// Сохраняем ID в контексте для использования в логах
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKey("request_id"), id)))
	})
}

// Logger — логирует входящие запросы и время их обработки
// ТЗ: пункт 10 (промежуточный слой: логгирование)
func Logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		// === ИСПРАВЛЕНИЕ: получаем request_id из контекста, а не из заголовков ===
		// RequestID middleware сохраняет ID в контексте: context.WithValue(..., "request_id", id)
		// Используем тот же тип ключа (contextKey), что и в middleware.RequestID
		reqID, _ := r.Context().Value(contextKey("request_id")).(string)

		// Логируем метод, путь и request_id (если есть)
		slog.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"request_id", reqID) // ← Теперь будет показывать реальный ID

		next.ServeHTTP(w, r)

		// Логируем статус и длительность обработки
		// Для статуса лучше использовать custom ResponseWriter, но для простоты оставим 200
		slog.Info("response",
			"status", http.StatusOK,
			"duration", time.Since(start).String())
	})
}

// Recover — перехватывает паники и возвращает 500 вместо падения сервера
// ТЗ: пункт 10 (промежуточный слой: recover)
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				// Логируем панику с уровнем ERROR
				slog.Error("panic recovered", "error", err)
				// Возвращаем клиенту стандартизированную ошибку (ТЗ: пункт 7)
				domain.WriteError(w, http.StatusInternalServerError, domain.ErrInternalServer.Code, domain.ErrInternalServer.Message)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// JWTAuth — middleware для проверки JWT-токена в заголовке Authorization
// ТЗ: пункт 5 (JWT через Authorization: Bearer)
func JWTAuth(secret string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Извлекаем заголовок Authorization
			auth := r.Header.Get("Authorization")
			// Проверяем формат: "Bearer <token>"
			if len(auth) < 8 || auth[:7] != "Bearer " {
				domain.WriteError(w, http.StatusUnauthorized, domain.ErrUnauthorized.Code, domain.ErrUnauthorized.Message)
				return
			}

			// Парсим и валидируем JWT-токен
			// ТЗ: пункт 5 — использование JWT для аутентификации
			token, err := jwt.Parse(auth[7:], func(t *jwt.Token) (interface{}, error) {
				return []byte(secret), nil // Секретный ключ из конфигурации
			})

			// Если токен невалиден или истёк — возвращаем 401
			if err != nil || !token.Valid {
				domain.WriteError(w, http.StatusUnauthorized, domain.ErrInvalidToken.Code, domain.ErrInvalidToken.Message)
				return
			}

			// Извлекаем ID пользователя (claim "sub") и сохраняем в контекст
			claims, _ := token.Claims.(jwt.MapClaims)
			uid, _ := claims["sub"].(string)
			// Передаём user_id в контекст для использования в хендлерах
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), UserIDKey, uid)))
		})
	}
}
