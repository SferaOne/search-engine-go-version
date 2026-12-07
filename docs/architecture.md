# Архитектура

Как устроен поисковый движок: стратегии, пайплайн, 2-этапный поиск, кэш,
remote-контур ПДН.

## Общая схема

```
POST /api/v1/search
        │
        ▼
  HTTP handler (валидация DTO)
        │
        ▼
  Engine ──► Redis cache (ключ = searchKeys + pagination + sort + target + mode)
        │            │ hit → ответ с подменой queryId
        │ miss
        ▼
  PipelineBuilder (выбор активных стратегий по searchKeys и target)
        │
        ▼
  Stage 1 (параллельно): policy_by_number, vehicle,
                         client_profile_id, customer, document
        │  customer/document заполняют PersonIDs в SearchContext
        ▼
  Stage 2: policy_by_person (terms по relation-полям)
        │
        ▼
  Блочный ответ → Redis PUT
```

## Входной контракт

`SearchRequest` — жёсткий DTO (`internal/domain/dto.go`): предопределённый набор
полей `searchKeys`, никаких произвольных запросов. Валидация выполняется в
HTTP-обработчике (`internal/server/http.go`) и является аналогом Bean Validation
Java-версии:

- `queryId` обязателен;
- `target` — одно из `POLICY | CUSTOMER | DOCUMENT` (пусто = `POLICY`);
- `personRole` — одно из `INSURER | INSURED | OWNER | DRIVER`;
- `pagination.page` по умолчанию 1, `pagination.size` — 20, максимум 100.

Нарушение → HTTP 400. Точные сообщения об ошибках — [Справочник API](api.md).

## Паттерн Strategy

Каждый тип поиска — реализация интерфейса `domain.Strategy`
(`internal/domain/strategy.go`):

```go
type Strategy interface {
    Name() string
    BlockName() string
    CanHandle(req SearchRequest) bool
    Execute(ctx context.Context, sc *SearchContext) (*ResultBlock, error)
}
```

- `CanHandle` — активируется ли стратегия по заполненным полям запроса;
- `Execute` — выполняет поиск; возвращает `nil`-блок, если возвращать нечего
  (например, stage 2 при пустом `PersonIDs`);
- `BlockName` — имя блока в `results` ответа.

Стратегии (`internal/search/strategies/`) и условия активации:

| Стратегия | Активируется при | Индекс | Блок ответа |
|-----------|------------------|--------|-------------|
| `policy_by_number` | `policyNumber` | `policy` | `policy` |
| `vehicle` | `vin` или `licensePlate` (при обоих — приоритет у `vin`) | `policy` | `policy` |
| `client_profile_id` | `clientProfileId` | `policy` | `policy` |
| `customer` | `passportNumber` или (`passportSeries` + `passportNumberOnly`) | `customer` | `customer` |
| `document` | `fullNumber` | `document` | `document` |
| `policy_by_person` | `passportNumber`, `passportSeries` или `fullNumber` | `policy` | `policy_by_person` |

ES-запросы стратегий (плоские top-level keyword-поля индекса `policy`):

| Стратегия | Условие ES |
|-----------|-----------|
| `policy_by_number` | `term policy_number.keyword` |
| `vehicle` | `term vin.keyword` либо `term license_plate.keyword` |
| `client_profile_id` | `term` по полю из `personRole`: `relation_insurer_ids.keyword` / `relation_insured_ids.keyword` / `relation_owner_ids.keyword` / `relation_driver_ids.keyword`; без роли — `insurer_id.keyword` |
| `customer` | `term documents.series` + `term documents.number` (серия выделяется из первых 4 символов `passportNumber`, если не задана отдельно) |
| `document` | `term full_number.keyword`, опционально `term doc_type.keyword` |
| `policy_by_person` | `terms` по тому же relation-полю, что и `client_profile_id` |

## Пайплайн (2 стадии)

`PipelineBuilder` (`internal/search/pipeline.go`) строит пайплайн в два шага:

1. Фильтрует реестр стратегий по `CanHandle`.
2. Раскладывает активные стратегии по стадиям и фильтрует по `target`:

   - `POLICY` (по умолчанию) — полный пайплайн: stage 1 + stage 2;
   - `CUSTOMER` — только стратегия `customer`;
   - `DOCUMENT` — только стратегия `document`.

Стадии исполняются последовательно, стратегии внутри стадии — параллельно
(`errgroup`).

### Обработка ошибок стратегий

Ошибка отдельной стратегии логируется (`[ERROR]`) и **не прерывает запрос**:
её блок просто не попадает в ответ. Это соответствует поведению Java-версии.
Полный отказ стадии происходит только при отмене контекста (например, клиент
отключился).

### SearchContext и 2-этапный поиск

Персональные данные (паспорт) не хранятся в основном индексе `policy`. Поиск
по ним двухэтапный:

```
Stage 1: passportNumber → индекс customer → customer_id ─┐
         fullNumber     → индекс document → object_id  ──┤→ SearchContext.PersonIDs
Stage 2: terms relation_*_ids = PersonIDs → индекс policy
```

- `customer` извлекает из найденных документов поле `customer_id`,
  `document` — поле `object_id`; оба пишут идентификаторы в
  `SearchContext.PersonIDs`.
- Stage 2 дедуплицирует `PersonIDs` и ищет полисы по `terms`-запросу.
- Целевое relation-поле stage 2 выбирается по `personRole`; без роли
  используется fallback `insurer_id.keyword`.

## Кэш

`Engine` (`internal/search/engine.go`) кэширует ответы в Redis:

- ключ: `search:v1:` + SHA-256 от `{searchKeys, page, size, sort, target, mode}`;
  `queryId` в ключ не входит — одинаковый поиск для разных запросов даёт один ключ;
- TTL: 5 минут;
- при попадании `queryId` ответа подменяется на `queryId` текущего запроса;
- ошибки Redis не фатальны: при недоступности кэша поиск выполняется как обычно.

`target` включён в ключ, чтобы ответы для разных целевых индексов не смешивались.
`mode` (local/remote) — чтобы ответы локального ES и удалённого контура ПДН
не смешивались. Ответ с ошибкой стратегии (например, недоступный remote-контур)
в кэш не пишется — иначе пустой результат отдавался бы из кэша весь TTL.

## Клиенты зависимостей

- **Elasticsearch** (`internal/elasticsearch/client.go`): стратегия передаёт
  только DSL-условие (`term`/`terms`/`bool`), клиент добавляет `from`, `size`,
  `sort` и `track_total_hits`. Ретраи: 3 попытки на статусах 502/503/504/429
  с backoff 100 мс × номер попытки.
- **Customer Profile** (`internal/customer/client.go`): в MVP делегирует в
  индекс `customer` того же Elasticsearch. Отдельный HTTP-сервис Customer
  Profile в текущем коде не подключается.
- **Document searcher** (`internal/document/client.go`): поиск по индексу
  `document` того же Elasticsearch.
- **Remote-контур ПДН** (`internal/remote/client.go`): при `SEARCH_MODE=remote`
  стратегии `customer` и `document` вместо локального Elasticsearch обращаются
  к удалённому инстансу search-engine (`REMOTE_ADDR`, по умолчанию
  `http://172.17.0.1:5671`): `POST /api/v1/search` c `target=CUSTOMER` /
  `DOCUMENT` и соответствующими `searchKeys`; из блочного ответа извлекается
  блок `customer` / `document`. Клиент реализует `customer.ProfileClient` и
  `document.Searcher`, поэтому сами стратегии и пайплайн не меняются.
  Таймаут HTTP-клиента — 4 с; `queryId` пробрасывается в удалённый запрос
  для сквозной трассировки.

  Изоляция ПДН в remote-режиме: прямой поиск с `target=CUSTOMER`/`DOCUMENT`
  запрещён (HTTP 400 на валидации, `internal/server/http.go`). ПДН-контур
  доступен только как proxy внутри полного пайплайна `target=POLICY`:
  стратегии `customer`/`document` ходят в удалённый сервис неявно, заполняя
  `PersonIDs` для stage 2.

## Наблюдаемость

Метрики Prometheus (`internal/observability/metrics.go`):

| Метрика | Смысл |
|---------|-------|
| `search_requests_total` | количество поисковых запросов |
| `search_latency_seconds` | гистограмма задержки запроса |
| `search_cache_hits_total` / `search_cache_misses_total` | попадания/промахи кэша |
| `search_errors_total` | количество ошибок стратегий |

## HTTP-сервер

`cmd/api/main.go` использует chi с middleware: `RequestID`, `RealIP`, `Logger`,
`Recoverer`, `Timeout` 5 с. Настройки `http.Server`: `ReadTimeout` 2 с,
`WriteTimeout` 5 с, `IdleTimeout` 60 с. По сигналам `SIGINT`/`SIGTERM`
выполняется graceful shutdown с дренажом до 10 с.

## Соответствие Java-версии

Go-версия повторяет эталонную Kotlin-реализацию (`java-version/`): те же 6
стратегий, те же имена блоков, та же 2-этапная схема, то же поведение кэша и
валидации. Отличия: в Go ошибка стратегии инкрементирует метрику
`search_errors_total`, а в ключ кэша добавлены `target` и `mode`.
