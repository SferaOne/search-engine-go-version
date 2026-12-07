# Конфигурация

Источник — `internal/config/config.go`, файл `config.yaml`, `cmd/api/main.go`
и `docker-compose.yml`.

## Приоритет источников

1. Переменные окружения;
2. `config.yaml` (путь задаётся `CONFIG_PATH`, по умолчанию `config.yaml`);
3. Встроенные дефолты.

Отсутствующий файл ошибкой не считается — работают дефолты и окружение.
Нечитаемый/некорректный YAML при явно заданном `CONFIG_PATH` — фатальная ошибка
при старте. Загруженная конфигурация логируется строкой
`[INFO] main: config: ...`.

## config.yaml

```yaml
http_addr: ":8080"
es_addr: "http://172.17.0.1:9200"
redis_addr: "172.19.0.1:6379"
search_mode: "local"
remote_addr: "http://172.17.0.1:5671"
```

## Переменные окружения

| Переменная | По умолчанию | Описание |
|------------|--------------|----------|
| `CONFIG_PATH` | `config.yaml` | Путь к YAML-конфигу |
| `HTTP_ADDR` | `:8080` | Адрес HTTP-сервера |
| `ES_ADDR` | `http://172.17.0.1:9200` | URL Elasticsearch |
| `REDIS_ADDR` | `172.19.0.1:6379` | Адрес Redis `host:port` |
| `SEARCH_MODE` | `local` | Режим стратегий `customer`/`document`: `local` — Elasticsearch, `remote` — удалённый контур ПДН |
| `REMOTE_ADDR` | `http://172.17.0.1:5671` | Базовый URL удалённого search-engine (используется при `SEARCH_MODE=remote`) |

Первые три переменные обязательны к настройке в окружении, где дефолты
не подходят: при старте сервис подключается к Elasticsearch и Redis и
завершается с ошибкой, если подключение не удалось (`elasticsearch: ...` /
`redis: ...` в логах).

Значения по умолчанию рассчитаны на запуск на хосте с docker-сетями
(172.17.x — bridge, 172.19.x — сеть docker-compose из локальной разработки).

## docker-compose

`docker-compose.yml` поднимает три сервиса:

| Сервис | Образ/сборка | Порты |
|--------|--------------|-------|
| `search-engine` | сборка из `Dockerfile` (Go 1.26, distroless) | 8080 |
| `elasticsearch` | `elasticsearch:8.14.0`, single-node, security off, heap 1 ГБ | 9200 |
| `redis` | `redis:7-alpine` | 6379 |

Compose задаёт параметры движка через переменные окружения — они имеют
приоритет над `config.yaml` из образа:

```yaml
ES_ADDR=http://elasticsearch:9200
REDIS_ADDR=redis:6379
SEARCH_MODE=local
REMOTE_ADDR=http://172.17.0.1:5671
```

Для правки конфига без пересборки можно смонтировать файл (закомментировано
в `docker-compose.yml`):

```yaml
volumes:
  - ./config.yaml:/app/config.yaml:ro
```

## Elasticsearch

Движок ожидает три индекса с плоскими top-level keyword-полями:

| Индекс | Используется стратегиями | Ключевые поля |
|--------|--------------------------|---------------|
| `policy` | `policy_by_number`, `vehicle`, `client_profile_id`, `policy_by_person` | `policy_number`, `vin`, `license_plate`, `insurer_id`, `relation_insurer_ids`, `relation_insured_ids`, `relation_owner_ids`, `relation_driver_ids` |
| `customer` | `customer` | `customer_id`, `documents[].series`, `documents[].number` |
| `document` | `document` | `full_number`, `doc_type`, `object_id` |

Рекомендуемый mapping и правила заполнения полей при записи —
`java-version/docs/ES_MAPPING_RECOMMENDATIONS.md`. Запросы идут к полям
с суффиксом `.keyword` — поля должны быть типа `keyword` (или text
с sub-field `keyword`). Примеры структуры документов: `customer.json`,
`document.json` в корне репозитория.

Клиент ES настроен на 3 ретрая при статусах 502/503/504/429 с backoff
100 мс × номер попытки.

## Redis

Используется только для кэша ответов. Ключи: `search:v1:<sha256>`, TTL 5 минут.
Ключ строится из `searchKeys` + `pagination` + `sort` + `target` + `SEARCH_MODE`.
Ответы с ошибками стратегий (например, недоступный remote-контур) не кэшируются.
Недоступность Redis не останавливает поиск: ошибки GET/SET логируются, запрос
выполняется мимо кэша.

Пул соединений: 50.

## Сборка и запуск без compose

```bash
go build -o bin/search-engine ./cmd/api
ES_ADDR=http://localhost:9200 REDIS_ADDR=localhost:6379 ./bin/search-engine
```

Без переменных окружения настройки берутся из `config.yaml` рядом с бинарником
(или по пути `CONFIG_PATH`).

Требуется Go 1.26 (версия в `go.mod`).
