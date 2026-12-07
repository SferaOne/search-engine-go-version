# Эксплуатация

Регулярные операции: проверка состояния, метрики, логи, диагностика проблем,
обновление сервиса.

## Проверка состояния

```bash
curl -s http://localhost:8080/health
```

Ожидается `{"status":"ok"}`. Эндпоинт не проверяет зависимости — доступность
Elasticsearch и Redis оценивайте по метрикам и логам.

## Метрики

```bash
curl -s http://localhost:8080/metrics | grep '^search_'
```

| Метрика | Норма |
|---------|-------|
| `search_requests_total` | растёт с трафиком |
| `search_cache_hits_total` / `search_cache_misses_total` | доля попаданий зависит от повторяемости запросов |
| `search_errors_total` | 0; рост = ошибки стратегий или ES |
| `search_latency_seconds` | смотрите квантили по гистограмме |

## Логи

Логи пишутся в stdout. Основные префиксы:

- `[DEBUG] handler:` — приём и разбор запроса, результат валидации;
- `[DEBUG] engine:` — ключ кэша, попадание/промах, сборка ответа;
- `[DEBUG] pipeline:` — активные стратегии, стадии, фильтрация по `target`;
- `[DEBUG] es.Search:` — тело ES-запроса и ответ/ошибка;
- `[DEBUG] remote:` — запросы к удалённому контуру ПДН;
- `[INFO]/[ERROR] [<queryId>] <Strategy>:` — исполнение стратегий.

Большая часть логов — уровень DEBUG (стандартный `log` без уровней, префикс
несёт смысловую нагрузку). `queryId` в строках стратегий позволяет собрать
полную трассу запроса:

```bash
docker compose logs search-engine | grep '<queryId>'
```

## Типовые проблемы

### Ответ 200, но `results` пуст

1. Проверьте логи стратегии: `[DEBUG] pipeline: strategy <name> cannot handle
   request` — ключи поиска не заполнены или названы иначе (см. [API](api.md)).
2. Если стратегия активировалась, но блока нет — ошибка стратегии: ищите
   `[ERROR] [<queryId>] strategy <name> failed` и рост `search_errors_total`.
3. Проверьте, что данные вообще есть: тот же запрос напрямую к Elasticsearch.

### Двухэтапный поиск по паспорту не находит полисы

1. В ответе есть блок `customer`, но нет `policy_by_person`: в индексе `policy`
   нет документов, где `relation_*_ids` содержит найденный `customer_id`.
   Проверьте заполнение relation-полей при записи
   (`java-version/docs/ES_MAPPING_RECOMMENDATIONS.md`).
2. Нет блока `customer`: проверьте индекс `customer` — поля `documents.series`
   и `documents.number`; `passportNumber` из запроса разбивается на серию
   (4 символа) и номер.
3. Роль: без `personRole` stage 2 ищет по `insurer_id.keyword` — задайте роль,
   если искомое лицо не страхователь.

### Кэш возвращает старые данные

TTL кэша — 5 минут, ключ строится из `searchKeys` + `pagination` + `sort` +
`target` + `SEARCH_MODE`. Изменения в ES появляются в кэше не сразу. Повтор
запроса с новым `queryId` не поможет — он не входит в ключ. Для отладки
очистите ключи кэша:

```bash
docker compose exec redis redis-cli --scan --pattern 'search:v1:*' | \
  xargs -r docker compose exec -T redis redis-cli del
```

### Сервис не стартует: `elasticsearch: ...` или `redis: ...`

Сервис при старте подключается к зависимостям и падает при неудаче. Проверьте
`ES_ADDR` и `REDIS_ADDR` и доступность портов. Внутри docker-compose адреса
`elasticsearch:9200` и `redis:6379`; вне compose — хост и порты 9200/6379.

### Ошибки Elasticsearch в логах (`es.Search: error response`)

Чаще всего — отсутствие индекса или поля в mapping. Тело ошибки ES логируется
полностью. Сверьте mapping с рекомендациями; запросы идут к полям `.keyword`.

### Remote-режим: ошибки `remote: status ...` или `remote: ...`

Стратегии `customer`/`document` не достучались до удалённого контура
(`REMOTE_ADDR`). Проверьте доступность удалённого search-engine и его логи.
Ответ с этой ошибкой в кэш не пишется — повторный запрос уйдёт в remote снова,
а не отдаст пустой результат из кэша.

## Обновление сервиса

1. Соберите новый образ: `docker-compose up --build -d search-engine`.
2. Проверьте `/health` и выполните контрольный запрос из [Быстрого старта](quickstart.md).
3. Откат — перезапуск предыдущего образа: `docker-compose up -d --no-deps
   --force-recreate search-engine` после `git checkout` предыдущего коммита.
   Состояние в самом сервисе не хранится, Redis и Elasticsearch при откате
   не трогаются.

Остановка: `Ctrl+C` или `SIGTERM` запускают graceful shutdown с дренажом
текущих запросов до 10 секунд.

## Локальная разработка

```bash
go build ./...     # сборка
go vet ./...       # статический анализ
go test ./...      # тесты (без внешних зависимостей)
```

Swagger-схемы генерируются из аннотаций в коде:

```bash
~/go/bin/swag init -g cmd/api/main.go -o docs
```

После изменения DTO обновите и [Справочник API](api.md) — он является
первоисточником контракта, а не сгенерированная схема.
