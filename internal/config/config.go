// ОТВЕТСТВЕННОСТЬ: Загрузка конфигурации из переменных окружения
// ТЗ: Гибкость настройки, безопасность

package config

import (
	"os"
	"time"
)

// Config — структура конфигурации приложения
// Все поля могут быть переопределены через переменные окружения
type Config struct {
	DBURL     string // Ссылка на PostgreSQL (ТЗ: пункт 1)
	JWTSecret string // Секретный ключ для подписи JWT (ТЗ: пункт 5)
	HTTPAddr  string // Адрес для прослушивания (например, ":8080")
	// === Таймауты (ТЗ: пункт 8) ===
	ReadTimeout  time.Duration // Макс. время чтения запроса
	WriteTimeout time.Duration // Макс. время отправки ответа
	IdleTimeout  time.Duration // Макс. время простоя соединения
}

// Load загружает конфигурацию: сначала env, затем дефолтные значения
// ТЗ: Гибкость для разных окружений (dev/stage/prod)
func Load() *Config {
	return &Config{
		// ТЗ: пункт 1 — Postgres через Docker
		// По умолчанию: localhost:5433 (порт из docker-compose)
		DBURL: getEnv("DB_URL", "postgres://postgres:postgres@localhost:5433/testmanager?sslmode=disable"),

		// ТЗ: пункт 5 — секрет для JWT (в prod менять на сложный!)
		JWTSecret: getEnv("JWT_SECRET", "dev-secret-key-change-me"),

		HTTPAddr: getEnv("HTTP_ADDR", ":8080"),

		// === Таймауты (ТЗ: пункт 8) ===
		// Защита от медленных клиентов и утечек соединений
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
}

// getEnv — хелпер: возвращает значение переменной окружения или fallback
// Паттерн: конфигурация через env — best practice для cloud-native приложений
func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
