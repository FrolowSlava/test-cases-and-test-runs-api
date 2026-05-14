-- Удаляем таблицы в обратном порядке (с учётом внешних ключей)
DROP TABLE IF EXISTS test_run_results CASCADE;
DROP TABLE IF EXISTS test_runs CASCADE;
DROP TABLE IF EXISTS test_suite_cases CASCADE;
DROP TABLE IF EXISTS test_suites CASCADE;
DROP TABLE IF EXISTS test_cases CASCADE;
DROP TABLE IF EXISTS users CASCADE;

-- Удаляем расширение UUID (если нужно)
DROP EXTENSION IF EXISTS "uuid-ossp";