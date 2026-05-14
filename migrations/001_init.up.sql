-- ОТВЕТСТВЕННОСТЬ: Создание схемы базы данных
-- ТЗ: Пункт 2 (миграции SQL обязательны), архитектура БД, индексы

-- Включаем расширение для генерации UUID (стандарт для Go + Postgres)
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

-- === Таблица пользователей (для аутентификации) ===
-- ТЗ: пункт 4 (пароли в bcrypt) → поле password_hash хранит хеш, а не пароль
CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    username VARCHAR(64) UNIQUE NOT NULL, -- Уникальное имя для входа
    password_hash VARCHAR(128) NOT NULL,  -- bcrypt-хеш пароля (ТЗ: пункт 4)
    created_at TIMESTAMPTZ DEFAULT NOW()
);

-- === Таблица тест-кейсов (ТЗ: "описание проверки") ===
CREATE TABLE test_cases (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name VARCHAR(255) NOT NULL,           -- Название (обязательно)
    steps TEXT,                           -- Пошаговая инструкция
    expected_result TEXT,                 -- Ожидаемый результат
    priority VARCHAR(10) NOT NULL CHECK (priority IN ('low', 'medium', 'high', 'critical')), -- Валидация на уровне БД
    status VARCHAR(20) NOT NULL CHECK (status IN ('draft', 'active', 'deprecated')),         -- Валидация статуса
    created_at TIMESTAMPTZ DEFAULT NOW(),
    updated_at TIMESTAMPTZ DEFAULT NOW()
);

-- === Таблица тестовых наборов / Suites (ТЗ: "группа тест кейсов, объединенных по смыслу") ===
CREATE TABLE test_suites (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name VARCHAR(255) NOT NULL,           -- Название набора
    description TEXT,                     -- Описание (опционально)
    created_at TIMESTAMPTZ DEFAULT NOW()
);

-- === Связующая таблица many-to-many (ТЗ: "объединять их в тестовые наборы") ===
-- Один кейс может быть в нескольких наборах, один набор содержит много кейсов
CREATE TABLE test_suite_cases (
    suite_id UUID NOT NULL REFERENCES test_suites(id) ON DELETE CASCADE, -- При удалении набора — удаляем связи
    case_id UUID NOT NULL REFERENCES test_cases(id) ON DELETE CASCADE,   -- При удалении кейса — удаляем связи
    PRIMARY KEY (suite_id, case_id) -- Уникальная пара: кейс не может быть добавлен в набор дважды
);

-- === Таблица тестовых прогонов / Runs (ТЗ: "конкретный запуск набора тест кейсов") ===
CREATE TABLE test_runs (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    suite_id UUID NOT NULL REFERENCES test_suites(id) ON DELETE CASCADE, -- Ссылка на исходный набор
    status VARCHAR(20) NOT NULL CHECK (status IN ('pending', 'in_progress', 'completed')) DEFAULT 'pending',
    created_at TIMESTAMPTZ DEFAULT NOW(),
    finished_at TIMESTAMPTZ -- Время завершения (заполняется при статусе completed)
);

-- === Таблица результатов выполнения (ТЗ: "фиксировать результаты выполнения") ===
-- Хранит статус каждого теста в конкретном прогоне
CREATE TABLE test_run_results (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    run_id UUID NOT NULL REFERENCES test_runs(id) ON DELETE CASCADE,   -- Ссылка на прогон
    case_id UUID NOT NULL REFERENCES test_cases(id) ON DELETE CASCADE, -- Ссылка на тест-кейс
    status VARCHAR(20) NOT NULL CHECK (status IN ('not_started', 'passed', 'failed', 'skipped')) DEFAULT 'not_started',
    comment TEXT,                     -- Комментарий тестировщика (опционально)
    executed_at TIMESTAMPTZ,          -- Время выполнения
    UNIQUE(run_id, case_id)           -- Один кейс не может иметь два результата в одном прогоне
);

-- === ИНДЕКСЫ ДЛЯ ОПТИМИЗАЦИИ (ТЗ: "Подумать, как лучше создать индексы") ===

-- Индекс для фильтрации кейсов по приоритету и статусу (частые запросы)
-- ТЗ: "Фильтрация тест кейсов по статусу и приоритету"
CREATE INDEX idx_test_cases_priority_status ON test_cases(priority, status);

-- Индекс для сортировки по времени создания (пагинация, "новые сначала")
-- ТЗ: пункт 9 (пагинация)
CREATE INDEX idx_test_cases_created ON test_cases(created_at DESC);

-- Индекс для фильтрации прогонов по статусу
-- ТЗ: "Фильтрация тест ранов по статусу"
CREATE INDEX idx_test_runs_status ON test_runs(status);

-- Индекс для сортировки прогонов по времени
CREATE INDEX idx_test_runs_created ON test_runs(created_at DESC);

-- Композитный индекс для быстрого подсчёта статистики по прогону
-- ТЗ: "показывать статистику" → запрос с GROUP BY / FILTER будет быстрым
CREATE INDEX idx_test_run_results_run_status ON test_run_results(run_id, status);