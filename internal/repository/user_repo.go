// ОТВЕТСТВЕННОСТЬ: Работа с пользователями на уровне базы данных (repository layer)
// ТЗ: Пункт 3 (архитектура handler/service/repo), пункт 4 (пароли в bcrypt),
//     функционал аутентификации (регистрация/логин)

package repository

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// UserRepo — репозиторий для работы с таблицей users
// Инкапсулирует все SQL-запросы, связанные с пользователями
// ТЗ: пункт 3 — разделение ответственности (repo не знает о HTTP/JSON/bcrypt)
type UserRepo struct {
	db *pgxpool.Pool // Пул соединений к PostgreSQL (эффективное переиспользование)
}

func NewUserRepo(db *pgxpool.Pool) *UserRepo {
	return &UserRepo{db: db}
}

// User — внутренняя структура для представления пользователя в БД
// Не экспортируется в domain, так как содержит только данные для аутентификации
// Пароль хранится в виде хеша (bcrypt) — см. пункт 4 ТЗ
type User struct {
	ID           string // UUID пользователя (генерируется в БД)
	Username     string // Уникальное имя для входа (логин)
	PasswordHash string // bcrypt-хеш пароля (НИКОГДА не хранится в открытом виде)
}

// CreateUser — регистрация нового пользователя в системе
// ТЗ: пункт 4 (пароли хранятся только в bcrypt)
// Важные аспекты:
// 1. Хеш пароля передаётся УЖЕ готовым из сервиса (bcrypt.GenerateFromPassword)
// 2. Репозиторий НЕ работает с открытыми паролями — только с хешами
// 3. UUID генерируется на стороне БД через gen_random_uuid() (расширение uuid-ossp)
// 4. Параметризованный запрос ($1, $2) защищает от SQL-инъекций
// 5. Контекст ctx позволяет отменить запрос при таймауте
// Возвращает: ошибку (nil при успехе) или ошибку БД (уникальность username и т.д.)
func (r *UserRepo) CreateUser(ctx context.Context, username, hash string) error {
	// Параметризованный INSERT-запрос:
	// - $1 = username, $2 = password_hash (bcrypt)
	// - gen_random_uuid() генерирует уникальный ID на стороне БД
	// - Уникальность username обеспечивается уникальным индексом в таблице (CREATE TABLE ... UNIQUE)
	_, err := r.db.Exec(ctx,
		`INSERT INTO users (id, username, password_hash) 
		 VALUES (gen_random_uuid(), $1, $2)`,
		username, hash)
	return err
}

// GetUserByUsername — поиск пользователя по имени для аутентификации
// ТЗ: пункт 4 (проверка пароля через bcrypt), пункт 5 (JWT-аутентификация)
// Используется в хендлере логина для:
// 1. Поиска пользователя по логину
// 2. Получения хеша пароля для сравнения через bcrypt.CompareHashAndPassword
// 3. Получения ID пользователя для включения в JWT-токен (claim "sub")
// Важно:
// - Возвращается только необходимый минимум данных (id, username, password_hash)
// - Пароль НИКОГДА не возвращается в открытом виде
// - Если пользователь не найден — возвращается ошибка (обработка в хендлере)
// - Контекст ctx позволяет отменить долгий запрос
// Возвращает: *User с данными для аутентификации или ошибку
func (r *UserRepo) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	var u User

	// Параметризованный SELECT-запрос (защита от SQL-инъекций):
	// - Выбираем только необходимые поля (не * для безопасности и эффективности)
	// - $1 = username (передаётся как параметр, а не конкатенируется в строку)
	// - WHERE username = $1 использует индекс уникальности для быстрого поиска
	err := r.db.QueryRow(ctx,
		`SELECT id, username, password_hash FROM users WHERE username = $1`,
		username).Scan(&u.ID, &u.Username, &u.PasswordHash)

	if err != nil {
		// pgx возвращает pgx.ErrNoRows, если запись не найдена
		// Хендлер интерпретирует это как "пользователь не найден" → 401 Unauthorized
		return nil, err
	}
	return &u, nil
}
