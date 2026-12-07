package search

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"search-engine/internal/domain"
	"search-engine/internal/observability"
)

type Cache interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
}

const cacheTTL = 5 * time.Minute

type Engine struct {
	builder *PipelineBuilder
	cache   Cache
	metrics *observability.Metrics
	// mode — режим работы стратегий customer/document ("local"|"remote").
	// Входит в ключ кэша: один и тот же запрос в разных режимах может
	// возвращать разные данные (локальный ES vs удалённый контур ПДН).
	mode string
}

func NewEngine(builder *PipelineBuilder, cache Cache, metrics *observability.Metrics, mode string) *Engine {
	return &Engine{
		builder: builder,
		cache:   cache,
		metrics: metrics,
		mode:    mode,
	}
}

func (e *Engine) Search(ctx context.Context, req domain.SearchRequest) domain.SearchResponse {
	start := time.Now()
	e.metrics.IncRequest()
	defer func() {
		e.metrics.ObserveLatency(time.Since(start).Seconds())
	}()

	log.Printf("[DEBUG] engine: starting search, queryId=%s", req.QueryID)

	cacheKey := e.cacheKey(req)
	log.Printf("[DEBUG] engine: cacheKey=%s", cacheKey)

	cached, err := e.cache.Get(ctx, cacheKey)
	if err != nil {
		log.Printf("[DEBUG] engine: cache.Get error (non-fatal): %v", err)
	} else if len(cached) > 0 {
		var resp domain.SearchResponse
		if err := json.Unmarshal(cached, &resp); err == nil {
			e.metrics.IncCacheHit()
			log.Printf("[INFO] [%s] cache hit, returning cached response", req.QueryID)
			// Как в Java: queryId ответа подменяется на queryId текущего запроса.
			resp.QueryID = req.QueryID
			return resp
		}
		log.Printf("[DEBUG] engine: cache data present but unmarshal failed: %v", err)
	}
	e.metrics.IncCacheMiss()
	log.Printf("[DEBUG] engine: cache MISS, proceeding with search")

	pipeline := e.builder.Build(req)

	results, failed := pipeline.Execute(ctx, req)
	if failed > 0 {
		e.metrics.IncError()
	}

	resp := domain.SearchResponse{
		QueryID:         req.QueryID,
		ExecutionTimeMs: time.Since(start).Milliseconds(),
		Results:         results,
	}
	log.Printf("[DEBUG] engine: response built, executionTimeMs=%d, resultBlocks=%d",
		resp.ExecutionTimeMs, len(results))

	// Ответ с ошибками стратегий (например, недоступный remote-контур)
	// не кэшируется: иначе пустой результат будет отдаваться из кэша весь TTL.
	if failed == 0 {
		if data, err := json.Marshal(resp); err == nil {
			if err := e.cache.Set(ctx, cacheKey, data, cacheTTL); err != nil {
				log.Printf("[DEBUG] engine: cache.Set error (non-fatal): %v", err)
			}
		}
	} else {
		log.Printf("[DEBUG] engine: skip cache.Set, %d strategy failed", failed)
	}

	return resp
}

// cacheKey — hash от searchKeys + pagination + sort + target + mode.
// queryId не входит — один и тот же поиск (как в Java; target и mode добавлены,
// чтобы ответы разных целевых индексов и режимов работы не смешивались в кэше).
func (e *Engine) cacheKey(req domain.SearchRequest) string {
	payload := struct {
		Keys   domain.SearchKeys   `json:"keys"`
		Page   int                 `json:"page"`
		Size   int                 `json:"size"`
		Sort   domain.Sort         `json:"sort"`
		Target domain.SearchTarget `json:"target"`
		Mode   string              `json:"mode"`
	}{
		Keys:   req.SearchKeys,
		Page:   req.Pagination.Page,
		Size:   req.Pagination.Size,
		Sort:   req.Sort,
		Target: req.Target,
		Mode:   e.mode,
	}
	raw, _ := json.Marshal(payload)
	return fmt.Sprintf("search:v1:%x", sha256.Sum256(raw))
}
