# Нагрузочный тест

k6 1.3.0, Go API и PostgreSQL 18 в локальном Docker. Медианы по прогонам с отдельной базой. Все проверки прошли, ошибок HTTP нет.

| Сценарий | Запросов/с | p95 создания PR | p95 замены ревьюера |
|---|---:|---:|---:|
| [Одна команда из 5 000 человек](tests/reviewer-pool.js), 10 VU | 906 | 33,1 мс | 33,7 мс |

В каждом из трёх прогонов 1 000 пар запросов на создание PR и замену ревьюера. Каждый пятый участник неактивен.

[Полный цикл из семи запросов](tests/k6-loadtest.js) с командами по четыре человека, 30 VU · 1 708 запросов/с, p95 HTTP 46,5 мс, p99 75,4 мс. Пять прогонов по 1 750 циклов после 200 циклов разогрева. p95 отдельных прогонов от 45,1 до 143 мс.

## Запуск

Сценарии сохраняют команды и PR. Используйте тестовую базу и при необходимости задайте `BASE_URL` (по умолчанию `http://localhost:8080`).

```sh
docker compose up -d --build
k6 run tests/reviewer-pool.js
k6 run --vus 30 --iterations 200 tests/k6-loadtest.js
k6 run --vus 30 --iterations 1750 -e DURATION=120s tests/k6-loadtest.js
```

[init.sql](migrations/init.sql) создаёт индекс для постраничной выдачи. Для старой базы с индексом только по ревьюеру выполните `CREATE INDEX IF NOT EXISTS idx_reviewers_page ON pull_requests_reviewers(reviewer_id, request_id);`.
