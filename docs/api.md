# Справочник API

Точный контракт поискового движка. Источник — код обработчика
`internal/server/http.go` и DTO `internal/domain/dto.go`.

## Endpoints

| Метод | Путь | Назначение |
|-------|------|-----------|
| `POST` | `/api/v1/search` | Поиск |
| `GET` | `/health` | Проверка живости |
| `GET` | `/metrics` | Метрики Prometheus |
| `GET` | `/swagger/*` | Swagger UI и схемы |

## POST /api/v1/search

### Тело запроса

| Поле | Тип | Обязательное | По умолчанию | Описание |
|------|-----|--------------|--------------|----------|
| `queryId` | string | да | — | Идентификатор запроса для трассировки. Возвращается в ответе без изменений |
| `searchKeys` | object | нет | `{}` | Ключи поиска (см. ниже) |
| `target` | string | нет | `POLICY` | Целевой индекс: `POLICY` \| `CUSTOMER` \| `DOCUMENT` |
| `pagination.page` | int | нет | `1` | Номер страницы, минимум 1 |
| `pagination.size` | int | нет | `20` | Размер страницы, 1–100 |
| `sort.field` | string | нет | — | Поле сортировки ES (например, `started_at`) |
| `sort.direction` | string | нет | `desc` | `asc` \| `desc` (регистр не важен; применяется только при заданном `sort.field`) |

### searchKeys

| Поле | Тип | Активируемая стратегия |
|------|-----|------------------------|
| `policyNumber` | string | `policy_by_number` |
| `vin` | string | `vehicle` (приоритетнее `licensePlate`) |
| `licensePlate` | string | `vehicle` |
| `clientProfileId` | string | `client_profile_id` |
| `passportNumber` | string | `customer` + `policy_by_person` (целиком: `0050455623` или `0050 455623`) |
| `passportSeries` + `passportNumberOnly` | string | `customer` + `policy_by_person` (работают только в паре) |
| `fullNumber` | string | `document` + `policy_by_person` (пробелы удаляются) |
| `docType` | string | уточняет `document`: `passport` \| `driver_license` \| `pts` \| `sts` \| `epts` |
| `personRole` | string | выбирает relation-поле: `INSURER` \| `INSURED` \| `OWNER` \| `DRIVER` |
| `lastName`, `firstName`, `patronymic` | string | в текущей версии стратегий не активируют |
| `productCode`, `status`, `dateFrom`, `dateTo` | string | в текущей версии стратегий не активируют |

### Валидация (HTTP 400)

| Условие | Сообщение об ошибке |
|---------|---------------------|
| `queryId` пустой | `queryId must not be blank` |
| `target` вне списка | `target must be one of: POLICY, CUSTOMER, DOCUMENT` |
| `target=CUSTOMER\|DOCUMENT` при `SEARCH_MODE=remote` | `target CUSTOMER is not allowed in remote mode: PDN search is available only via target POLICY` |
| `personRole` вне списка | `personRole must be one of: INSURER, INSURED, OWNER, DRIVER` |
| `pagination.size` > 100 | `size must be <= 100` |
| отрицательные `page`/`size` | `page must be >= 1` / `size must be >= 1` |
| тело не является JSON | `invalid json` |

Нюансы:

- `page: 0` и `size: 0` ошибкой не считаются — подставляются дефолты 1 и 20;
  отклоняются только отрицательные значения;
- тело ответа при ошибке: `{"error":"<сообщение>"}`.

Если ни одна стратегия не активирована (все `searchKeys` пусты), возвращается
HTTP 200 с пустым `results: {}` — пайплайн из нуля стадий.

### Успешный ответ (HTTP 200)

```json
{
  "queryId": "550e8400-e29b-41d4-a716-446655440000",
  "executionTimeMs": 12,
  "results": {
    "policy": {
      "total": 1,
      "page": 1,
      "size": 20,
      "items": [ { "policy_id": "...", "policy_number": "709-18-808011-25" } ]
    }
  }
}
```

| Поле | Описание |
|------|----------|
| `queryId` | Из запроса; при попадании в кэш — из текущего запроса, а не из закэшированного |
| `executionTimeMs` | Время выполнения поиска, мс |
| `results` | Блоки по именам: `policy`, `customer`, `document`, `policy_by_person` |
| `results.<block>.total` | Общее число найденных документов |
| `results.<block>.page`, `.size` | Пагинация |
| `results.<block>.items` | Документы `_source` из Elasticsearch без преобразований |

Блоки, чьи стратегии не активировались или завершились ошибкой, в `results`
отсутствуют.

Сортировка (`sort`) применяется только к блокам, которые идут напрямую через
общий ES-клиент (`policy`, `policy_by_person`). Блоки `customer` и `document`
всегда возвращаются в порядке релевантности ES.

### Примеры

Поиск по номеру полиса:

```bash
curl -X POST http://localhost:8080/api/v1/search \
  -H "Content-Type: application/json" \
  -d '{"queryId":"r1","searchKeys":{"policyNumber":"709-18-808011-25"}}'
```

Двухэтапный поиск по паспорту с фильтром по роли:

```bash
curl -X POST http://localhost:8080/api/v1/search \
  -H "Content-Type: application/json" \
  -d '{
    "queryId":"r2",
    "searchKeys":{"passportNumber":"0050455623","personRole":"INSURED"}
  }'
```

Возможный ответ (сокращён):

```json
{
  "queryId": "r2",
  "executionTimeMs": 45,
  "results": {
    "customer": {
      "total": 1, "page": 1, "size": 20,
      "items": [ { "customer_id": "6b93599a-d476-4644-9354-5429b1d0f216" } ]
    },
    "policy_by_person": {
      "total": 1, "page": 1, "size": 20,
      "items": [ { "policy_number": "617-72-363319-24" } ]
    }
  }
}
```

Только клиенты:

```bash
curl -X POST http://localhost:8080/api/v1/search \
  -H "Content-Type: application/json" \
  -d '{"queryId":"r3","searchKeys":{"passportNumber":"0050455623"},"target":"CUSTOMER"}'
```

Ошибка валидации:

```bash
curl -X POST http://localhost:8080/api/v1/search \
  -H "Content-Type: application/json" \
  -d '{"queryId":"","searchKeys":{}}'
# HTTP 400: {"error":"queryId must not be blank"}
```

### Коды ответов

| Код | Когда |
|-----|-------|
| 200 | Поиск выполнен (включая пустой результат) |
| 400 | Нарушение валидации DTO |
| 500 | Паника внутри обработчика (`{"error":"internal panic"}`) |

Ошибки отдельных стратегий и недоступность Elasticsearch/Redis к HTTP 500 не
приводят: запрос возвращает 200 с частичным или пустым `results`. Диагностика —
в логах и метрике `search_errors_total`.

## Ограничения

- Таймауты: чтение запроса 2 с, запись ответа 5 с, общий таймаут middleware 5 с.
- Поля `lastName`, `firstName`, `patronymic`, `productCode`, `status`, `dateFrom`,
  `dateTo` принимаются, но стратегий для них в текущей версии нет.
- Авторизация и rate limiting на уровне движка отсутствуют — предполагается,
  что их обеспечивает API Gateway.
- Генерируемая Swagger-схема (`docs/swagger.yaml`, UI на `/swagger/index.html`)
  может отставать от DTO — первоисточник контракта: этот документ и код.
