# Конфигурируемый поисковый движок

## Архитектурное решение — v1.1

## 1. Цель

Перевести поисковый движок на **конфигурируемую архитектуру**, где каждая «тема поиска»
(например, поиск по полисам, поиск по клиентам) описывается декларативно: либо через Go-код,
либо через YAML-файлы, загружаемые при старте.

Текущие жёстко зашитые стратегии (`PolicyNumberStrategy`, `VehicleStrategy` и т.д.)
продолжают работать параллельно. Новые темы поиска добавляются через конфигурацию без
написания Go-кода.

---

## 2. Термины

| Термин | Описание |
|--------|----------|
| **SearchConfig** | Описание одной темы поиска: тип трансляции, индексы, маппинг полей, параметры |
| **Тип трансляции** | Способ получения данных: `es_direct` (прямой ES-запрос) или `http_forward` (HTTP-вызов другого инстанса) |
| **GenericConfigurableStrategy** | Единая стратегия, параметризованная `SearchConfig`. Заменяет N жёстких стратегий одной. |
| **Trigger** | Поле `SearchKeys`, заполнение которого активирует стратегию |
| **Field Mapping** | Правило преобразования поля из `SearchKeys` в поле ES-запроса или DTO внешнего сервиса |
| **Priority** | Числовое значение (lower = раньше). Определяет порядок выполнения стратегий внутри пайплайна. Стратегии с одинаковым приоритетом выполняются параллельно. |
| **Output Mapping** | Правило извлечения данных из ответа стратегии в `intermediate`-контекст для передачи в зависимые стратегии |
| **Input Mapping** | Правило чтения данных из `intermediate`-контекста и подстановки в запрос текущей стратегии. Поддерживает условный выбор целевого поля. |
| **Условный маппинг** | Выбор целевого поля ES-запроса в зависимости от значения поля в `SearchKeys` (например, роли искомого лица) |

---

## 3. Архитектура

### 3.1. Высокоуровневая схема

```
                        ┌──────────────────────┐
                        │   SearchRequest       │
                        │   (единый DTO)        │
                        └──────────┬───────────┘
                                   │
                                   ▼
                        ┌──────────────────────┐
                        │   PipelineBuilder     │
                        │                      │
                        │ 1. Старые стратегии  │ ← существуют как есть
                        │ 2. SearchConfigLoader │ ← загружает YAML/код
                        │ 3. GenericStrategy   │ ← параметризуется SearchConfig
                        └──────────┬───────────┘
                                   │
                    ┌──────────────┴──────────────┐
                    │                             │
                    ▼                             ▼
           ┌──────────────────┐        ┌──────────────────────┐
           │  es_direct       │        │  http_forward        │
           │  ──────────      │        │  ──────────          │
           │  ES Client       │        │  HTTP Client         │
           │  (тот же инстанс)│        │  (другой инстанс)    │
           └────────┬─────────┘        └──────────┬───────────┘
                    │                             │
                    ▼                             ▼
           ┌──────────────────┐        ┌──────────────────────┐
           │ Elasticsearch    │        │ Search Engine        │
           │ (policy и др.)   │        │ (customer и др.)     │
           └──────────────────┘        └──────────────────────┘
                    │                             │
                    └─────────────┬───────────────┘
                                  ▼
                        ┌──────────────────────┐
                        │  SearchResponse      │
                        │  (блочный ответ)     │
                        └──────────────────────┘
```

### 3.2. Пайплайн и приоритеты

Стратегии выстраиваются в пайплайн на основе двух механизмов:

1. **Priority** (число) — определяет базовый порядок. Меньшее значение = раньше.
   Стратегии с одинаковым приоритетом выполняются **параллельно** в одной стадии.
2. **Dependencies** (список имён стратегий) — жёсткая зависимость: стратегия не стартует,
   пока не завершатся все указанные. Используется для передачи данных через `intermediate`.

Алгоритм построения стадий:

```
1. Сортируем активные стратегии по priority (asc)
2. Для каждой стратегии проверяем, выполнены ли её Dependencies
3. Стратегии с одинаковым priority и выполненными зависимостями → одна стадия (параллельно)
4. Переходим к следующей стадии
```

Пример для двухступенчатого поиска:

```
Стратегия          Priority  Dependencies
─────────────────  ────────  ─────────────
customer           10        []
policy_by_customer 20        [customer]

Стадия 0 (priority=10): customer          → параллельно (одна)
Стадия 1 (priority=20): policy_by_customer → после customer (dependency выполнена)

Пример с несколькими стратегиями:
─────────────────  ────────  ─────────────
customer           10        []
policy             20        []
policy_by_customer 20        [customer]
vehicle            20        []

Стадия 0 (priority=10): customer
Стадия 1 (priority=20): policy, policy_by_customer, vehicle  → все параллельно
  (policy_by_customer стартует, т.к. customer уже выполнен на стадии 0)
```

### 3.3. Компоненты

#### SearchConfig — модель конфигурации

```go
package domain

// Тип трансляции
type TranslationType string

const (
    TranslationESDirect   TranslationType = "es_direct"
    TranslationHTTPForward TranslationType = "http_forward"
)

// Маппинг поля: из SearchKeys -> в целевое поле
type FieldMapping struct {
    SourceField string // "searchKeys.policyNumber" или "searchKeys.passportNumber"
    TargetField string // "policy_number.keyword"
    Operator    string // "term" | "match" | "range" | "extract"
    // Опциональные параметры для оператора
    Options     map[string]any
}

// Триггер активации стратегии
type Trigger struct {
    Field string // "searchKeys.policyNumber"
}

// Конфигурация одного поискового назначения (policy, customer, ...)
type SearchConfig struct {
    Name           string          // имя блока в results
    Description    string          // человекочитаемое описание
    Type           TranslationType // es_direct | http_forward
    Priority       int             // порядок в пайплайне (lower = раньше)
    Terminating    bool
    Dependencies   []string        // имена стратегий, которые должны выполниться раньше
    Triggers       []Trigger       // поля, заполнение которых активирует стратегию

    // Для es_direct
    Indices        []string        // ES индексы
    FieldMappings  []FieldMapping  // маппинг полей в ES-запрос
    InputMappings  []InputMapping  // чтение из intermediate-контекста
    SortFields     []string        // допустимые поля сортировки

    // Для http_forward
    ServiceURL     string          // базовый URL внешнего сервиса
    RequestDTO     *RequestDTOConfig // описание DTO для запроса
    ResponseConfig *ResponseConfig   // маппинг ответа

    // Извлечение данных из ответа в intermediate-контекст
    Output         *OutputConfig

    Options        map[string]any  // дополнительные опции
}

// Конфигурация DTO для http_forward
type RequestDTOConfig struct {
    // Маппинг полей из основного SearchKeys в DTO внешнего запроса
    FieldMappings []RequestFieldMapping
}

type RequestFieldMapping struct {
    SourceField string // путь в исходном SearchKeys
    TargetField string // путь в DTO внешнего запроса
    // Трансформация перед отправкой:
    //   "direct"       — как есть
    //   "extract_series" — первые N символов (PassportNumber → серия)
    //   "extract_number" — остальные символы (PassportNumber → номер)
    Transform    string
    TransformParams map[string]any
}

// Конфигурация маппинга ответа
type ResponseConfig struct {
    BlockName string // имя блока в итоговом ответе
    // Опционально: JSONPath для извлечения данных
    // Если не указан, используется стандартный SearchResponse
}

// Извлечение данных из ответа стратегии в intermediate-контекст
type OutputConfig struct {
    ExtractField string // путь в _source (например "customer_id")
    StoreAs      string // ключ в intermediate (например "customerIds")
    AsList       bool   // если true — собираем список из всех hits
}

// Чтение данных из intermediate-контекста в запрос текущей стратегии
type InputMapping struct {
    From       string             // ключ в intermediate (например "customerIds")
    Operator   string             // "terms" | "term" | "match"
    // Условный выбор целевого поля в зависимости от значения в SearchKeys
    Targets    []ConditionalTarget
    Fallback   string             // целевое поле, если ни одно условие не подошло
}

// Условный выбор целевого поля ES-запроса
type ConditionalTarget struct {
    When       string  // условие, например "searchKeys.personRole == insurer"
    Target     string  // целевое поле, например "data.insurer_id"
}
```

#### GenericConfigurableStrategy

Одна стратегия, которая принимает `SearchConfig` и работает по алгоритму:

```
CanHandle(req):
  1. Для каждого Trigger проверяем, есть ли значение в соответствующем поле SearchKeys
  2. Если хотя бы один триггер сработал → true

Execute(req, intermediate):
  1. Смотрим req.SearchConfig.Type
  2. Если es_direct:
     a. Собираем bool-запрос из FieldMappings (только те поля, которые заполнены)
     b. Добавляем clauses из InputMappings (читаем из intermediate)
        — для каждого InputMapping выбираем целевое поле через ConditionalTarget
     c. es.Search(ctx, config.Indices, query)
     d. Формируем ResultBlock из ответа
  3. Если http_forward:
     a. Собираем DTO запроса через RequestDTOConfig.FieldMappings
     b. Добавляем pagination/sort из req
     c. HTTP POST → config.ServiceURL
     d. Парсим ответ согласно ResponseConfig
     e. Формируем ResultBlock
  4. Если config.Output задан:
     a. Извлекаем значения из ответа (extract_field)
     b. Записываем в intermediate[store_as] (как список или одиночное значение)
```

#### ES-Direct: построение запроса

По `FieldMappings` и заполненным полям `SearchKeys` формируется `bool`-запрос:

```go
func buildESQuery(req SearchRequest, config SearchConfig, intermediate map[string]any) map[string]any {
    must := []map[string]any{}
    
    // 1. FieldMappings — из SearchKeys
    for _, fm := range config.FieldMappings {
        value := extractField(req.SearchKeys, fm.SourceField)
        if value == "" {
            continue
        }
        switch fm.Operator {
        case "term":
            must = append(must, map[string]any{
                "term": map[string]any{fm.TargetField: value},
            })
        case "match":
            must = append(must, map[string]any{
                "match": map[string]any{fm.TargetField: value},
            })
        case "range":
            // dateFrom/dateTo
        }
    }
    
    // 2. InputMappings — из intermediate-контекста
    for _, im := range config.InputMappings {
        value, ok := intermediate[im.From]
        if !ok {
            continue
        }
        // Выбираем целевое поле через условные правила
        target := im.Fallback
        for _, ct := range im.Targets {
            if evalCondition(req, ct.When) {
                target = ct.Target
                break
            }
        }
        must = append(must, map[string]any{
            im.Operator: map[string]any{target: value},
        })
    }
    
    query := map[string]any{
        "query": map[string]any{
            "bool": map[string]any{
                "must": must,
            },
        },
        "from": (req.Pagination.Page - 1) * req.Pagination.Size,
        "size": req.Pagination.Size,
    }
    
    // Сортировка
    if req.Sort.Field != "" {
        query["sort"] = []map[string]any{
            {req.Sort.Field: map[string]any{"order": strings.ToLower(req.Sort.Direction)}},
        }
    }
    
    return query
}

// evalCondition проверяет простое условие вида "searchKeys.personRole == insurer"
func evalCondition(req SearchRequest, condition string) bool {
    // парсим "field == value", извлекаем значение поля из req.SearchKeys
    // возвращаем true если совпадает
}
```

#### HTTP-Forward: формирование запроса к другому инстансу

Для `PassportNumber` → customer:

1. Из `SearchKeys.PassportNumber` (например, `"0050455623"`) извлекаем:
   - `passportSeries = "0050"` (первые 4 символа) — если transform=extract_series
   - `passportNumber = "455623"` (остальные) — если transform=extract_number
2. Формируем `SearchRequest` для customer:
   ```json
   {
     "queryId": "<тот же>",
     "searchKeys": {
       "passportSeries": "0050",
       "passportNumber": "455623"
     },
     "pagination": { "page": 1, "size": 20 },
     "sort": { "field": "", "direction": "ASC" }
   }
   ```
3. HTTP POST на `http://customer-service:8080/api/v1/search`
4. Получаем `SearchResponse` → извлекаем блок `results["customer"]`

---

## 4. Формат YAML-конфига

### 4.1. Es-direct (поиск по policy)

```yaml
# configs/policy.yaml
name: policy
type: es_direct
description: "Поиск по полисам (policy index)"
priority: 20
terminating: true
dependencies: []

triggers:
  - field: searchKeys.policyNumber
  - field: searchKeys.vin
  - field: searchKeys.clientProfileId
  - field: searchKeys.phone
  - field: searchKeys.email
  - field: searchKeys.lastName
  - field: searchKeys.firstName
  - field: searchKeys.patronymic
  - field: searchKeys.dateFrom
  - field: searchKeys.dateTo
  - field: searchKeys.productCode
  - field: searchKeys.status

indices:
  - policy

field_mappings:
  - source: searchKeys.policyNumber
    target: policy_number.keyword
    operator: term
  - source: searchKeys.vin
    target: vin.keyword
    operator: term
  - source: searchKeys.clientProfileId
    target: clientProfileId
    operator: term
  - source: searchKeys.phone
    target: phone.keyword
    operator: term
  - source: searchKeys.email
    target: email.keyword
    operator: term
  - source: searchKeys.lastName
    target: lastName.keyword
    operator: term
  - source: searchKeys.firstName
    target: firstName.keyword
    operator: term
  - source: searchKeys.patronymic
    target: patronymic.keyword
    operator: term
  - source: searchKeys.productCode
    target: productCode.keyword
    operator: term
  - source: searchKeys.status
    target: status.keyword
    operator: term
  - source: searchKeys.dateFrom
    target: started_at
    operator: range
    options:
      relation: "gte"
  - source: searchKeys.dateTo
    target: started_at
    operator: range
    options:
      relation: "lte"
  - source: searchKeys.data.*
    target: data.{key}.keyword
    operator: term

response:
  block_name: policy

sort_fields:
  - started_at
  - issued_at
  - premium_amount
```

### 4.2. HTTP-Forward (поиск по customer)

```yaml
# configs/customer.yaml
name: customer
type: http_forward
description: "Поиск по клиентам (customer index, другой инстанс)"
priority: 10
terminating: false
dependencies: []

triggers:
  - field: searchKeys.passportNumber

service:
  url: "http://customer-service:8080/api/v1/search"
  timeout_ms: 5000

request_dto:
  # Маппинг полей из основного SearchKeys в DTO для customer
  field_mappings:
    - source: searchKeys.passportNumber
      # target: searchKeys.passportNumber — если customer ожидает passportNumber целиком
      # Либо разделяем на серию и номер:
      target: searchKeys.passportNumber
      transform: direct
      # Альтернатива:
      # - source: searchKeys.passportNumber
      #   target: searchKeys.passportSeries
      #   transform: extract_series
      #   transform_params:
      #     length: 4
      # - source: searchKeys.passportNumber
      #   target: searchKeys.passportNumber
      #   transform: extract_number
      #   transform_params:
      #     offset: 4

  # Фиксированные поля в DTO (если нужно)
  static_fields:
    pagination.page: 1
    pagination.size: 20

response:
  block_name: customer

# Извлекаем customer_id из ответа и сохраняем в intermediate
output:
  extract_field: customer_id
  store_as: customerIds
  as_list: true
```

### 4.3. Двухступенчатый поиск: customer → policy (es_direct с input_mappings)

Это конфигурация **второй ступени**. Она зависит от стратегии `customer` (priority=10),
читает `customerIds` из intermediate-контекста и ищет полисы по `data.insurer_id`
или `data.relations.INSURED.id` — в зависимости от роли искомого лица (`searchKeys.personRole`).

```yaml
# configs/policy-by-customer.yaml
name: policy_by_customer
type: es_direct
description: "Поиск полисов по customer_id (2-я ступень после customer-поиска)"
priority: 20
terminating: false
dependencies:
  - customer

# Стратегия активируется, если есть passportNumber (т.к. customer-поиск запускается по нему)
# и personRole указывает, чьё это паспорт
triggers:
  - field: searchKeys.passportNumber

indices:
  - policy

# Поле из SearchKeys, определяющее роль искомого лица.
# Значения: insurer | insured | owner | driver
# Если не указано — используется fallback_target

input_mappings:
  - from: customerIds
    operator: terms
    targets:
      - when: "searchKeys.personRole == insurer"
        target: data.insurer_id
      - when: "searchKeys.personRole == insured"
        target: data.relations.INSURED.id
      - when: "searchKeys.personRole == owner"
        target: data.relations.OWNER.id
      - when: "searchKeys.personRole == driver"
        target: data.relations.DRIVER.id
    fallback: data.insurer_id

response:
  block_name: policy

sort_fields:
  - started_at
  - issued_at
  - premium_amount
```

**Логика работы:**

```
Шаг 1 (priority=10): customer (http_forward)
  │  POST → customer-service → получаем customer_id(s)
  │  output: intermediate["customerIds"] = ["uuid1", "uuid2", ...]
  │
  ▼
Шаг 2 (priority=20): policy_by_customer (es_direct)
  │  Читаем intermediate["customerIds"]
  │  Определяем целевое поле:
  │    personRole == "insurer"  → data.insurer_id
  │    personRole == "insured"  → data.relations.INSURED.id
  │    personRole == "owner"    → data.relations.OWNER.id
  │    personRole == "driver"   → data.relations.DRIVER.id
  │    (нет роли)               → data.insurer_id (fallback)
  │  ES-запрос:
  │    { "query": { "bool": { "must": [
  │      { "terms": { "data.insurer_id": ["uuid1","uuid2"] } }
  │    ]}}}
  │
  ▼
  Результат: блок "policy" в итоговом ответе
```

### 4.4. DTO для customer

> **Важно:** в `SearchKeys` добавляется новое поле `personRole` — роль искомого лица.
> Оно определяет, по какому полю полиса искать customer_id на 2-й ступени.

```go
// Дополнение к SearchKeys
type SearchKeys struct {
    // ... существующие поля ...
    PersonRole string `json:"personRole"` // insurer | insured | owner | driver
}
```

Customer-инстанс ожидает свой `SearchRequest` со своим `SearchKeys`:

```go
// Внутренний DTO для customer-сервиса (может быть отдельный пакет)
type CustomerSearchRequest struct {
    QueryID    string            `json:"queryId"`
    SearchKeys CustomerSearchKeys `json:"searchKeys"`
    Pagination Pagination        `json:"pagination"`
    Sort       Sort              `json:"sort"`
}

type CustomerSearchKeys struct {
    PassportSeries string `json:"passportSeries"`
    PassportNumber string `json:"passportNumber"`
}
```

Customer-инстанс использует свою конфигурацию (YAML или код) для `es_direct`:

```yaml
# configs/customer-search.yaml (на customer-инстансе)
name: customer
type: es_direct
terminating: false
dependencies: []

triggers:
  - field: searchKeys.passportNumber
  - field: field: searchKeys.passportSeries

indices:
  - customer

field_mappings:
  - source: searchKeys.passportSeries
    target: documents.series
    operator: term
    # Если серия указана — используется в bool must
    # Если не указана — пропускается (только номер)
  - source: searchKeys.passportNumber
    target: documents.number
    operator: term

response:
  block_name: customer

sort_fields: []
```

Логика формирования ES-запроса для customer:

- Если `passportSeries` + `passportNumber` заполнены → `bool must` с двумя `term`
- Если только `passportNumber` → один `term` (без оборачивания в `bool`)
- Результат: `customer` блок в ответе

---

## 5. Загрузка конфигурации

### 5.1. Загрузчик YAML

```go
package config

type Loader struct {
    configDir string
}

func NewLoader(configDir string) *Loader

func (l *Loader) LoadAll() ([]domain.SearchConfig, error) {
    // 1. Читаем все *.yaml из configDir
    // 2. Парсим каждый в SearchConfig
    // 3. Валидируем (обязательные поля, корректность маппингов)
    // 4. Возвращаем список
}
```

### 5.2. Интеграция в main.go

```go
func main() {
    // ... существующий код ...
    
    // Загрузка конфигураций
    configDir := getEnv("SEARCH_CONFIG_DIR", "./configs")
    configLoader := config.NewLoader(configDir)
    searchConfigs, err := configLoader.LoadAll()
    if err != nil {
        log.Fatalf("load configs: %v", err)
    }
    
    // Создаём GenericConfigurableStrategy для каждой конфигурации
    var genericStrategies []domain.Strategy
    for _, cfg := range searchConfigs {
        genericStrategies = append(genericStrategies, 
            strategies.NewGenericStrategy(cfg, esClient, httpClient))
    }
    
    // Общий реестр: старые стратегии + новые
    strategyRegistry := append(
        []domain.Strategy{
            strategies.NewPolicyNumberStrategy(esClient),
            // ... остальные старые ...
        },
        genericStrategies...,
    )
    
    // ... остальной код ...
}
```

### 5.3. HTTP-клиент для forward-запросов

Для `http_forward`-трансляций потребуется HTTP-клиент с:
- Настраиваемым таймаутом
- Circuit breaker (уже есть `sony/gobreaker`)
- Метриками (латентность, ошибки)
- Повторами (retry) для временных ошибок

```go
package client

type ForwardClient struct {
    http    *http.Client
    breaker *gobreaker.CircuitBreaker
}

func (c *ForwardClient) Search(ctx context.Context, url string, req domain.SearchRequest) (*domain.SearchResponse, error) {
    // 1. Сериализуем req в JSON
    // 2. POST на url
    // 3. Десериализуем ответ
    // 4. Возвращаем SearchResponse
}
```

---

## 6. Пограничные случаи и обработка ошибок

### 6.1. Конфликт конфигураций

Если два `SearchConfig` имеют одинаковый `name` — ошибка при загрузке.
Если одинаковый `response.block_name` — ошибка при загрузке (будет перезапись блоков).

### 6.2. Незаполненные поля

Для `es_direct`: если ни одно поле из `FieldMappings` не заполнено → стратегия не активируется (CanHandle=false).
Для `http_forward`: если ни одно поле из `RequestDTOConfig` не заполнено → не активируется.

### 6.3. Таймауты при http_forward

Если внешний сервис не ответил за `timeout_ms` → ошибка, стратегия возвращает ошибку, пайплайн прерывается (если стратегия Terminating) или продолжается.

### 6.4. Невалидный YAML

При ошибке парсинга или валидации — логируем и пропускаем файл, сервис стартует без этой конфигурации.

---

## 7. План реализации

### Этап 1: Модели и загрузчик

| Задача | Файлы | Проверка |
|--------|-------|----------|
| 1.1. Добавить `SearchConfig`, `TranslationType`, `FieldMapping`, `Trigger` в `domain/` | `internal/domain/search_config.go` | Компиляция |
| 1.2. Добавить `Priority`, `OutputConfig`, `InputMapping`, `ConditionalTarget` | `internal/domain/search_config.go` | Компиляция |
| 1.3. Реализовать `config.Loader` для YAML (с валидацией priority, output, input_mappings) | `internal/config/loader.go` | Юнит-тест с тестовым YAML |
| 1.4. Добавить `RequestDTOConfig`, `ResponseConfig` | `internal/domain/search_config.go` | Компиляция |
| 1.5. Добавить CustomerSearchKeys DTO + `PersonRole` в SearchKeys | `internal/domain/dto.go`, `internal/domain/customer_dto.go` | Компиляция |

### Этап 2: GenericConfigurableStrategy

| Задача | Файлы | Проверка |
|--------|-------|----------|
| 2.1. Реализовать `GenericStrategy` (es_direct) | `internal/search/strategies/generic.go` | Юнит-тест с mockES |
| 2.2. Реализовать `buildESQuery` по FieldMappings | `internal/search/strategies/generic.go` | Юнит-тест |
| 2.3. Реализовать обработку `InputMappings` с `ConditionalTarget` | `internal/search/strategies/generic.go` | Юнит-тест (personRole → target) |
| 2.4. Реализовать обработку `OutputConfig` (запись в intermediate) | `internal/search/strategies/generic.go` | Юнит-тест |
| 2.5. Реализовать `GenericStrategy` (http_forward) | `internal/search/strategies/generic.go` | Интеграционный тест |
| 2.6. Реализовать `ForwardClient` | `internal/client/forward.go` | Юнит-тест с mock-сервером |
| 2.7. Реализовать `evalCondition` для условных маппингов | `internal/search/strategies/generic.go` | Юнит-тест |

### Этап 3: Пайплайн с приоритетами

| Задача | Файлы | Проверка |
|--------|-------|----------|
| 3.1. Обновить `PipelineBuilder.resolveStages` для учёта priority | `internal/search/pipeline.go` | Юнит-тест (priority ordering) |
| 3.2. Интеграция: dependencies имеют приоритет над priority | `internal/search/pipeline.go` | Юнит-тест (dep + priority) |

### Этап 4: Интеграция

| Задача | Файлы | Проверка |
|--------|-------|----------|
| 4.1. Подключить загрузчик в `main.go` | `cmd/api/main.go` | Сервис стартует |
| 4.2. Создать YAML-конфиг для policy (es_direct) | `configs/policy.yaml` | Ручное тестирование |
| 4.3. Создать YAML-конфиг для customer (http_forward) | `configs/customer.yaml` | Ручное тестирование |
| 4.4. Создать YAML-конфиг для policy-by-customer (2-я ступень) | `configs/policy-by-customer.yaml` | Ручное тестирование |
| 4.5. Написать E2E-тест двухступенчатого поиска | `tests/e2e/` | customer → policy проходит |

### Этап 5: Документация и чистка

| Задача | Проверка |
|--------|----------|
| 5.1. Обновить README.md | — |
| 5.2. Добавить примеры YAML-конфигов в docs/ | — |

---

## 8. Открытые вопросы

1. **Формат PassportNumber**: передавать целиком на customer-сервис или делить на серию/номер на текущем сервисе?
   - *Вариант А*: передаём как есть, customer сам парсит (проще, меньше связанности)
   - *Вариант Б*: делим на стороне текущего сервиса (прозрачнее, но нужно определить правила деления)

2. **Трансформации данных**: какие ещё трансформации могут потребоваться кроме `extract_series`/`extract_number`?
   - Телефон: очистка от форматирования (`+7(999)123-45-67` → `79991234567`)
   - Дата: приведение к формату ES

3. **Data-поля (map)**: текущая стратегия `DataFieldStrategy` работает с `map[string]string` из `SearchKeys.Data`.
   В конфиге для таких полей нужно указать `source: searchKeys.data.{key}`, а при построении запроса
   подставлять конкретные ключи из запроса. Предлагается обрабатывать как special case в триггере.

4. **Пагинация для http_forward**: customer-инстанс поддерживает пагинацию так же, как и основной.
   Нужно ли передавать пагинацию из основного запроса или использовать фиксированную (как в примере YAML)?

5. **Circuit breaker для http_forward**: использовать существующий `sony/gobreaker` или реализовать новый?

6. **Сортировка для customer**: какие поля сортировки поддерживает customer-инстанс?
   В документации customer_response.json есть `full_name`, `birth_date`, `created_at` — их и нужно указать.

7. **PersonRole — обязательное или опциональное поле?**
   Если `personRole` не указан в запросе, используется `fallback` (`data.insurer_id`).
   Нужно ли валидировать, что при поиске по паспорту `personRole` обязательно?
   Или fallback-логика достаточна?

8. **Множественные роли**: может ли один запрос искать сразу по нескольким ролям
   (например, и страховщик, и застрахованный — один и тот же паспорт)?
   Если да — нужен `should` вместо `must` в input_mappings, либо несколько input_mappings
   с разными target-полями и `operator: terms` + `bool should`.

9. **Конфликт priority и dependencies**: если у стратегии A priority=20 и dependency=[B],
   а у B priority=30, то A не сможет выполниться раньше B по priority.
   Предлагается: dependencies имеют приоритет над priority — стратегия ждёт свои зависимости
   независимо от числового приоритета. Подтвердить подход.

10. **Дедупликация результатов**: если `policy` и `policy_by_customer` обе активны и возвращают
    результаты в блок `policy`, элементы могут дублироваться. Нужна ли дедупликация по `policy_id`?

---

## 9. Примеры YAML-конфигов (черновик)

### 9.1. policy.yaml (es_direct)

См. раздел 4.1.

### 9.2. customer.yaml (http_forward)

См. раздел 4.2.

### 9.3. policy-by-customer.yaml (es_direct, 2-я ступень)

```yaml
# configs/policy-by-customer.yaml
name: policy_by_customer
type: es_direct
description: "Поиск полисов по customer_id (2-я ступень)"
priority: 20
terminating: false
dependencies:
  - customer

triggers:
  - field: searchKeys.passportNumber

indices:
  - policy

input_mappings:
  - from: customerIds
    operator: terms
    targets:
      - when: "searchKeys.personRole == insurer"
        target: data.insurer_id
      - when: "searchKeys.personRole == insured"
        target: data.relations.INSURED.id
      - when: "searchKeys.personRole == owner"
        target: data.relations.OWNER.id
      - when: "searchKeys.personRole == driver"
        target: data.relations.DRIVER.id
    fallback: data.insurer_id

response:
  block_name: policy

sort_fields:
  - started_at
  - issued_at
  - premium_amount
```

### 9.4. customer-search.yaml (на customer-инстансе, es_direct)

```yaml
# configs/customer-search.yaml
name: customer
type: es_direct
description: "Поиск по клиентам (customer index)"
terminating: false
dependencies: []

triggers:
  - field: searchKeys.passportNumber
  - field: searchKeys.passportSeries

indices:
  - customer

field_mappings:
  - source: searchKeys.passportSeries
    target: documents.series
    operator: term
    options:
      skip_if_empty: true       # если серия не указана — пропускаем
  - source: searchKeys.passportNumber
    target: documents.number
    operator: term

response:
  block_name: customer

sort_fields:
  - full_name.keyword
  - birth_date
  - documents.issued_at
```

---

## 10. Структура новых файлов

```
internal/
  domain/
    search_config.go       # SearchConfig, FieldMapping, Trigger, TranslationType,
                           # OutputConfig, InputMapping, ConditionalTarget
  config/
    loader.go              # YAML-загрузчик
    loader_test.go         # тесты загрузчика
  client/
    forward.go             # HTTP-клиент для forward-запросов
    forward_test.go        # тесты forward-клиента
  search/
    strategies/
      generic.go           # GenericConfigurableStrategy
      generic_test.go      # тесты GenericStrategy
configs/
  policy.yaml              # конфиг для policy (es_direct)
  customer.yaml            # конфиг для customer (http_forward, stage 1)
  policy-by-customer.yaml  # конфиг для policy по customer_id (es_direct, stage 2)
```
