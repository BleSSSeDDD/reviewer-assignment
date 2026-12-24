# reviewer-assignment

Go-сервис назначает до двух активных ревьюеров из команды автора PR.
Можно заменить ревьюера, посмотреть назначения пользователя и отметить PR как слитый.

```sh
docker compose up -d --build
```

API доступен на `http://localhost:8080`. Сначала создайте команду через `POST /team/add`, затем PR через `POST /pullRequest/create`.
Форматы запросов и ответов — в [openapi.yml](openapi.yml).

Compose собирает сервис из текущего кода и запускает его с PostgreSQL.
[k6 в Docker](test-results.md) · 30 VU · 771→3110 RPS, p95 82,6→17,9 мс.
