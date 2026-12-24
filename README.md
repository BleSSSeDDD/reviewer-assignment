# reviewer-assignment

Go-сервис назначает до двух активных ревьюеров из команды автора PR.
Можно заменить ревьюера, посмотреть назначения пользователя и отметить PR как слитый.

```sh
docker compose up -d --build
```

API доступен на `http://localhost:8080`. Сначала создайте команду через `POST /team/add`, затем PR через `POST /pullRequest/create`.
Форматы запросов и ответов — в [openapi.yml](openapi.yml).

Compose собирает сервис из текущего кода и запускает его с PostgreSQL.
[k6 в Docker](test-results.md) · 10 VU/30с · 984 запроса/с, p95 25мс, ошибок 0/29 876.
