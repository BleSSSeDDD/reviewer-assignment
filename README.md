# reviewer-assignment

Go-сервис назначает до двух активных ревьюеров из команды автора PR.
Можно заменить ревьюера, посмотреть назначения пользователя и отметить PR как слитый.

```sh
docker compose up -d --build
```

API доступен на `http://localhost:8080`. Сначала создайте команду через `POST /team/add`, затем PR через `POST /pullRequest/create`.
Форматы запросов и ответов — в [openapi.yml](openapi.yml).

Compose собирает сервис из текущего кода и запускает его с PostgreSQL.
[Сценарии k6](tests/) · [Результаты нагрузочного теста](test-results.md)
