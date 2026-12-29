# reviewer-assignment

Go-сервис назначает до двух активных ревьюеров из команды автора PR.
Можно заменить ревьюера, посмотреть назначения пользователя и отметить PR как слитый.

```sh
docker compose up -d --build
```

API доступен на `http://localhost:8080`. Сначала создайте команду через `POST /team/add`, затем PR через `POST /pullRequest/create`.
Форматы запросов и ответов — в [openapi.yml](openapi.yml).

Compose собирает сервис из текущего кода и запускает его с PostgreSQL.
[k6 в Docker](test-results.md) · 30 VU · 3 110 запросов/с · p95 17,9 мс · p99 23,8 мс.
