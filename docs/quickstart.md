# Быстрый старт

Запуск поискового движка и первый поисковый запрос.

## Предварительные требования

- Docker и Docker Compose;
- `curl` или любой другой HTTP-клиент.

Альтернатива без Docker: Go 1.26 (версия в `go.mod`), локальные Elasticsearch 8.x
и Redis 7.

## Запуск через Docker Compose

1. Из корня репозитория поднимите стек (движок, Elasticsearch, Redis):

   ```bash
   docker-compose up --build
   ```

   Первый запуск занимает несколько минут: скачиваются образы и собирается
   Go-бинарник.

2. Дождитесь в логах контейнера `search-engine` строк:

   ```
   server listening on :8080
   ```

3. Проверьте здоровье сервиса:

   ```bash
   curl http://localhost:8080/health
   ```

   Ожидаемый ответ: `{"status":"ok"}`.

## Первый запрос

Поиск полиса по номеру:

```bash
curl -X POST http://localhost:8080/api/v1/search \
  -H "Content-Type: application/json" \
  -d '{
    "queryId": "550e8400-e29b-41d4-a716-446655440000",
    "searchKeys": {
      "policyNumber": "709-18-808011-25"
    },
    "pagination": {"page": 1, "size": 20}
  }'
```

`queryId` — обязательная непустая строка для трассировки; возвращается в ответе
без изменений.

Успешный ответ (HTTP 200) имеет вид:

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

Если данные в Elasticsearch отсутствуют, запрос вернёт 200 с пустым блоком
(`"total": 0`, `"items": []` или без блока `policy`). Полный контракт запроса
и ответа — [Справочник API](api.md).

## Другие примеры ключей поиска

Поиск по VIN:

```json
{ "queryId": "r2", "searchKeys": { "vin": "RYGTS6F9Y9C5K7T7Y" } }
```

Двухэтапный поиск по паспорту (клиент → его полисы):

```json
{
  "queryId": "r3",
  "searchKeys": {
    "passportNumber": "0050455623",
    "personRole": "INSURED"
  }
}
```

Поиск по номеру водительского удостоверения:

```json
{
  "queryId": "r4",
  "searchKeys": {
    "fullNumber": "1369594406",
    "personRole": "INSURER"
  }
}
```

Только клиенты, без полисов:

```json
{
  "queryId": "r5",
  "searchKeys": { "passportNumber": "0050455623" },
  "target": "CUSTOMER"
}
```

## Запуск без Docker

1. Убедитесь, что Elasticsearch (порт 9200) и Redis (порт 6379) доступны.
2. Укажите адреса зависимостей и запустите:

   ```bash
   export ES_ADDR=http://localhost:9200
   export REDIS_ADDR=localhost:6379
   go run ./cmd/api
   ```

   Сервис при старте подключается к Elasticsearch и Redis; если подключение
   не удалось, он завершается с ошибкой. Все переменные окружения описаны
   в [Конфигурации](configuration.md).

## Тесты

```bash
go test ./...
```

Тесты не требуют внешних зависимостей: Elasticsearch и Redis заменены
in-memory заглушками.

## Что дальше

- [Архитектура](architecture.md) — как выбираются и исполняются стратегии.
- [Эксплуатация](operations.md) — метрики, логи, диагностика.
