# reviewer-assignment

Сервис на Go назначает до двух ревьюеров на PR.

## GitHub Actions

[Workflow](.github/workflows/reviewers.yml) работает без сервера и БД. В переменной репозитория `REVIEWERS_JSON` перечислите участников с правом записи и их пути, например `{"<login>":["server/","go.mod"]}`. Приоритет у специалистов по изменённым файлам, затем у тех, кто ведёт меньше ревью. `[]` означает отсутствие специализации.

Сводка запуска показывает кандидатов, после merge — время до первого ревью и слияния. Для PR из этого же репозитория можно включить отправку запросов. Укажите `pull-requests: write` и `dry-run: 'false'`. Без списка участников назначения отключены.

## API

```sh
docker compose up -d --build
```

На `http://localhost:8080` создайте команду через `POST /team/add`, затем PR через `POST /pullRequest/create`. Замена ревьюера, список назначений и merge описаны в [OpenAPI](openapi.yml).

Для вебхука задайте `GITHUB_WEBHOOK_SECRET`, `GITHUB_REPOSITORY` (`owner/repo`), `REVIEWER_GITHUB_TOKEN` с правом записи в Pull requests и `REVIEWERS_JSON`. `POST /github/webhook` принимает события `pull_request` в JSON, `GET /github/stats` возвращает среднее время до ревью и слияния в секундах.

[k6 в Docker](test-results.md) · 5 000 участников, 10 VU · медиана создания PR **6,54 мс**, замены ревьюера **6,85 мс**.
