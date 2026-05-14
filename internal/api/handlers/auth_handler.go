// ОТВЕТСТВЕННОСТЬ: Обработка запросов регистрации и логина
// ТЗ: Пункты 4, 5 (bcrypt, JWT Bearer), 6 (валидация), 7 (единый формат ошибок)

package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt" // ТЗ: пункт 4 — хеширование паролей через bcrypt

	"github.com/example/testmanager/internal/domain"
	"github.com/example/testmanager/internal/repository"
)

type AuthHandler struct {
	userRepo  *repository.UserRepo
	jwtSecret string
}

func NewAuthHandler(userRepo *repository.UserRepo, jwtSecret string) *AuthHandler {
	return &AuthHandler{userRepo: userRepo, jwtSecret: jwtSecret}
}

// readBody — вспомогательная функция для чтения тела запроса
// Позволяет прочитать Body несколько раз (для логирования + парсинга)
func readBody(r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	r.Body = io.NopCloser(bytes.NewBuffer(body)) // Восстанавливаем Body для дальнейшего чтения
	return body, nil
}

// Register — обработка POST /auth/register
// ТЗ: пункт 4 (пароли только в bcrypt), пункт 6 (валидация), пункт 7 (единый формат ошибок)
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	// Чтение и логирование сырого тела запроса (для отладки)
	rawBody, err := readBody(r)
	if err != nil {
		slog.Error("failed to read body", "error", err)
		domain.WriteError(w, http.StatusBadRequest, domain.ErrBadRequest.Code, "failed to read request")
		return
	}
	slog.Info("register request", "raw_body", string(rawBody), "content_type", r.Header.Get("Content-Type"))

	// Парсинг JSON в структуру
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(rawBody, &req); err != nil {
		slog.Error("failed to parse JSON", "error", err, "body", string(rawBody))
		domain.WriteError(w, http.StatusBadRequest, domain.ErrBadRequest.Code, "invalid JSON format")
		return
	}

	// === ВАЛИДАЦИЯ ВХОДНЫХ ДАННЫХ (ТЗ: пункт 6) ===
	// Простая ручная валидация: поля не должны быть пустыми
	if req.Username == "" || req.Password == "" {
		domain.WriteError(w, http.StatusBadRequest, domain.ErrBadRequest.Code, "username and password required")
		return
	}

	// === ХЕШИРОВАНИЕ ПАРОЛЯ через BCRYPT (ТЗ: пункт 4) ===
	// bcrypt — криптографически стойкая функция хеширования с "солью"
	// Пароль никогда не хранится в открытом виде
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		slog.Error("failed to hash password", "error", err)
		domain.WriteError(w, http.StatusInternalServerError, domain.ErrInternalServer.Code, "failed to hash password")
		return
	}

	// Сохранение пользователя в БД
	if err := h.userRepo.CreateUser(r.Context(), req.Username, string(hash)); err != nil {
		slog.Error("failed to create user", "error", err)
		domain.WriteError(w, http.StatusInternalServerError, domain.ErrInternalServer.Code, err.Error())
		return
	}

	// Ответ: 201 Created, тело пустое (стандарт REST для создания ресурса)
	// ТЗ: пункт 7 — единый формат ошибок (WriteError), здесь — успешный ответ
	w.Header().Set("Content-Type", "application/json; charset=utf-8") // Поддержка кириллицы
	w.WriteHeader(http.StatusCreated)
}

// Login — обработка POST /auth/login
// ТЗ: пункт 5 (JWT через Authorization: Bearer), пункт 4 (bcrypt для проверки пароля)
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	rawBody, err := readBody(r)
	if err != nil {
		slog.Error("failed to read body", "error", err)
		domain.WriteError(w, http.StatusBadRequest, domain.ErrBadRequest.Code, "failed to read request")
		return
	}
	slog.Info("login request", "raw_body", string(rawBody), "content_type", r.Header.Get("Content-Type"))

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(rawBody, &req); err != nil {
		slog.Error("failed to parse JSON", "error", err, "body", string(rawBody))
		domain.WriteError(w, http.StatusBadRequest, domain.ErrBadRequest.Code, "invalid JSON format")
		return
	}

	// Поиск пользователя по имени
	user, err := h.userRepo.GetUserByUsername(r.Context(), req.Username)
	if err != nil {
		slog.Warn("user not found", "username", req.Username)
		// ТЗ: пункт 7 — единый формат ошибок
		domain.WriteError(w, http.StatusUnauthorized, domain.ErrUnauthorized.Code, "user not found")
		return
	}

	// === ПРОВЕРКА ПАРОЛЯ ЧЕРЕЗ BCRYPT (ТЗ: пункт 4) ===
	// CompareHashAndPassword сравнивает хеш из БД с введённым паролем
	// Работает константное время для защиты от timing-атак
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		slog.Warn("invalid password", "username", req.Username)
		domain.WriteError(w, http.StatusUnauthorized, domain.ErrUnauthorized.Code, "invalid password")
		return
	}

	// === ГЕНЕРАЦИЯ JWT-ТОКЕНА (ТЗ: пункт 5) ===
	// Токен содержит:
	// - sub (subject): ID пользователя
	// - exp (expiration): время истечения (24 часа)
	// Подпись производится секретным ключом (JWT_SECRET из config)
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": user.ID,
		"exp": time.Now().Add(24 * time.Hour).Unix(),
	})
	tokenString, err := token.SignedString([]byte(h.jwtSecret))
	if err != nil {
		slog.Error("failed to sign token", "error", err)
		domain.WriteError(w, http.StatusInternalServerError, domain.ErrInternalServer.Code, "failed to sign token")
		return
	}

	// === ОТВЕТ С ТОКЕНОМ ===
	// Клиент должен использовать токен в заголовке: Authorization: Bearer <token>
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false) // Отключаем экранирование для корректного отображения кириллицы
	enc.Encode(map[string]string{"token": tokenString})
}
