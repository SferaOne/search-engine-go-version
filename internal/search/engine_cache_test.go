package search

import (
	"context"
	"errors"
	"testing"

	"search-engine/internal/domain"
	"search-engine/internal/search/strategies"
)

// failingCustomerStrategy — эмулирует недоступный remote-контур.
type failingCustomerStrategy struct{}

func (f *failingCustomerStrategy) Name() string      { return "customer" }
func (f *failingCustomerStrategy) BlockName() string { return "customer" }
func (f *failingCustomerStrategy) CanHandle(req domain.SearchRequest) bool {
	return req.SearchKeys.PassportNumber != ""
}
func (f *failingCustomerStrategy) Execute(_ context.Context, _ *domain.SearchContext) (*domain.ResultBlock, error) {
	return nil, errors.New("remote: connection refused")
}

// TestFailedResponseNotCached — ответ с ошибкой стратегии не должен попадать
// в кэш: иначе пустой результат отдаётся из кэша весь TTL даже после
// восстановления зависимости.
func TestFailedResponseNotCached(t *testing.T) {
	builder := NewPipelineBuilder([]domain.Strategy{&failingCustomerStrategy{}})
	cache := newMemCache()
	engine := NewEngine(builder, cache, testMetrics, "remote")

	req := domain.SearchRequest{
		QueryID:    "fail-1",
		Pagination: domain.Pagination{Page: 1, Size: 20},
		SearchKeys: domain.SearchKeys{PassportNumber: "0974395339"},
	}

	resp1 := engine.Search(context.Background(), req)
	if len(resp1.Results) != 0 {
		t.Fatalf("expected empty results on failure, got %v", resp1.Results)
	}
	if len(cache.data) != 0 {
		t.Errorf("expected nothing cached after failure, got %d entries", len(cache.data))
	}

	// Повторный запрос — снова мимо кэша (стратегия вызвалась бы снова).
	engine.Search(context.Background(), req)
	if len(cache.data) != 0 {
		t.Errorf("expected nothing cached after repeated failure, got %d entries", len(cache.data))
	}
}

// TestCacheKeyIncludesMode — одинаковый запрос в режимах local и remote
// должен иметь разные ключи кэша.
func TestCacheKeyIncludesMode(t *testing.T) {
	builder := NewPipelineBuilder(nil)
	req := domain.SearchRequest{
		Pagination: domain.Pagination{Page: 1, Size: 20},
		SearchKeys: domain.SearchKeys{PassportNumber: "0974395339"},
	}

	localKey := NewEngine(builder, newMemCache(), testMetrics, "local").cacheKey(req)
	remoteKey := NewEngine(builder, newMemCache(), testMetrics, "remote").cacheKey(req)

	if localKey == remoteKey {
		t.Errorf("expected different cache keys for local/remote modes, got %s", localKey)
	}
}

// TestModeIsolatesCacheEntries — ответ, закэшированный в local-режиме,
// не должен отдаваться в remote-режиме (и наоборот).
func TestModeIsolatesCacheEntries(t *testing.T) {
	es := &stubES{docs: map[string][]map[string]any{
		"policy": {{"policy_id": "p1", "policy_number": polOsago1}},
	}}
	builder := NewPipelineBuilder([]domain.Strategy{
		strategies.NewPolicyByNumberStrategy(es),
	})
	cache := newMemCache()

	req := domain.SearchRequest{
		QueryID:    "mode-1",
		Pagination: domain.Pagination{Page: 1, Size: 20},
		SearchKeys: domain.SearchKeys{PolicyNumber: polOsago1},
	}

	localEngine := NewEngine(builder, cache, testMetrics, "local")
	remoteEngine := NewEngine(builder, cache, testMetrics, "remote")

	localEngine.Search(context.Background(), req)
	if len(cache.data) != 1 {
		t.Fatalf("expected 1 cached entry, got %d", len(cache.data))
	}

	// remote-движок с тем же кэшем: закэшированный local-ответ не виден.
	remoteEngine.Search(context.Background(), req)
	if len(cache.data) != 2 {
		t.Errorf("expected separate cache entry for remote mode, total %d", len(cache.data))
	}
}
