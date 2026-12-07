# Search Engine

Высоконагруженный поисковый движок-фасад над Elasticsearch.

## Архитектура

- **Жёсткий входной DTO** — предопределённый набор полей, валидация на входе (400 при нарушениях).
- **Паттерн Strategy** — каждый тип поиска = отдельная стратегия. Линейное расширение.
- **Pipeline (2 этапа)** — stage 1 (policy_by_number, vehicle, client_profile_id, customer, document) исполняется параллельно; stage 2 (policy_by_person) — после заполнения personIds.
- **Target** — `POLICY` (полный 2-этапный пайплайн), `CUSTOMER` (только customer), `DOCUMENT` (только document).
- **Remote-контур ПДН** — `SEARCH_MODE=remote`: стратегии `customer`/`document` уходят на удалённый search-engine (`REMOTE_ADDR`, по умолчанию `http://172.17.0.1:5671`) с `target=CUSTOMER`/`DOCUMENT`; `local` (по умолчанию) — Elasticsearch. В remote-режиме прямой поиск с `target=CUSTOMER`/`DOCUMENT` запрещён (400) — ПДН доступен только как proxy внутри `target=POLICY`.
- **Конфигурация** — `config.yaml` (дефолты) + переменные окружения (приоритет выше); путь к файлу — `CONFIG_PATH`. Подробнее: [docs/configuration.md](docs/configuration.md).
- **Устойчивость** — ошибка отдельной стратегии логируется и не прерывает запрос.
- **Кэш Redis** — ключ = hash от searchKeys + pagination + sort + target + mode; при попадании queryId ответа подменяется на queryId запроса.
- **Изоляция ПДН** — двухэтапная схема: паспорт → Customer Profile (индекс customer) → полисы по relation-полям.

## Документация

- [Обзор и навигация](docs/README.md)
- [Быстрый старт](docs/quickstart.md)
- [Архитектура](docs/architecture.md)
- [Справочник API](docs/api.md)
- [Конфигурация](docs/configuration.md)
- [Эксплуатация](docs/operations.md)

## Запуск

```bash
docker-compose up --build
```

## API

```bash
curl -X POST http://localhost:8080/api/v1/search   -H "Content-Type: application/json"   -d '{
    "queryId": "550e8400-e29b-41d4-a716-446655440000",
    "searchKeys": {
      "policyNumber": "709-18-808011-25"
    },
    "pagination": {"page": 1, "size": 20},
    "sort": {"field": "started_at", "direction": "DESC"}
  }'
```

Ключи поиска (`searchKeys`): `policyNumber`, `vin`, `licensePlate`, `clientProfileId`, `passportNumber` (или `passportSeries` + `passportNumberOnly`), `fullNumber` + `docType`, `personRole` (`INSURER | INSURED | OWNER | DRIVER`).

## Метрики

Prometheus: http://localhost:8080/metrics

## Структура проекта

```
cmd/api/main.go
internal/
  domain/          # DTO, SearchContext, интерфейс Strategy
  search/          # Engine, PipelineBuilder (stage1/stage2 + target)
  search/strategies/ # 6 стратегий
  customer/        # Customer Profile client (индекс customer)
  document/        # Document searcher (индекс document)
  remote/          # HTTP-клиент к удалённому контуру ПДН (SEARCH_MODE=remote)
  elasticsearch/   # ES client (Search + from/size/sort)
  cache/           # Redis
  observability/   # Prometheus метрики
  server/          # HTTP handlers + валидация
```

Эталонная реализация: `java-version/` (Kotlin/Spring Boot, v0.2).
