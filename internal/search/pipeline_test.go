package search

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"search-engine/internal/customer"
	"search-engine/internal/document"
	"search-engine/internal/domain"
	"search-engine/internal/observability"
	"search-engine/internal/search/strategies"
)

// stubES — in-memory клиент ES (сценарии из java-version SearchServiceTest).
type stubES struct {
	docs map[string][]map[string]any
}

func (f *stubES) Search(_ context.Context, indices []string, query map[string]any, pagination domain.Pagination, _ domain.Sort) (domain.ResultBlock, error) {
	var source []map[string]any
	for _, idx := range indices {
		source = append(source, f.docs[idx]...)
	}

	matched := make([]map[string]any, 0)
	for _, doc := range source {
		if matches(doc, query) {
			matched = append(matched, doc)
		}
	}

	from := (pagination.Page - 1) * pagination.Size
	block := domain.ResultBlock{
		Total: int64(len(matched)),
		Page:  pagination.Page,
		Size:  pagination.Size,
	}
	for i := from; i < len(matched) && i < from+pagination.Size; i++ {
		raw, err := json.Marshal(matched[i])
		if err != nil {
			continue
		}
		block.Items = append(block.Items, raw)
	}
	return block, nil
}

func matches(doc map[string]any, query map[string]any) bool {
	if term, ok := query["term"].(map[string]any); ok {
		for field, value := range term {
			return fieldEquals(doc, field, value)
		}
	}
	if terms, ok := query["terms"].(map[string]any); ok {
		for field, values := range terms {
			list, ok := values.([]string)
			if !ok {
				return false
			}
			for _, v := range list {
				if fieldEquals(doc, field, v) {
					return true
				}
			}
			return false
		}
	}
	if boolQ, ok := query["bool"].(map[string]any); ok {
		must, _ := boolQ["must"].([]map[string]any)
		for _, clause := range must {
			if !matches(doc, clause) {
				return false
			}
		}
		return true
	}
	return true
}

func fieldEquals(doc map[string]any, field string, value any) bool {
	const suffix = ".keyword"
	key := field
	if len(field) > len(suffix) && field[len(field)-len(suffix):] == suffix {
		key = field[:len(field)-len(suffix)]
	}
	for _, v := range pathValues(doc, key) {
		switch list := v.(type) {
		case []string:
			if s, ok := value.(string); ok {
				for _, item := range list {
					if item == s {
						return true
					}
				}
			}
		case []any:
			for _, item := range list {
				if item == value {
					return true
				}
			}
		default:
			if v == value {
				return true
			}
		}
	}
	return false
}

func pathValues(doc map[string]any, key string) []any {
	if v, ok := doc[key]; ok {
		return []any{v}
	}
	parts := split2(key, ".")
	if parts == nil {
		return nil
	}
	switch nested := doc[parts[0]].(type) {
	case map[string]any:
		return pathValues(nested, parts[1])
	case []any:
		var out []any
		for _, item := range nested {
			if m, ok := item.(map[string]any); ok {
				out = append(out, pathValues(m, parts[1])...)
			}
		}
		return out
	}
	return nil
}

func split2(s, sep string) []string {
	for i := 0; i+len(sep) <= len(s); i++ {
		if s[i:i+len(sep)] == sep {
			return []string{s[:i], s[i+len(sep):]}
		}
	}
	return nil
}

// memCache — in-memory реализация Cache.
type memCache struct {
	data map[string][]byte
}

func newMemCache() *memCache { return &memCache{data: map[string][]byte{}} }

func (c *memCache) Get(_ context.Context, key string) ([]byte, error) {
	if v, ok := c.data[key]; ok {
		return v, nil
	}
	return nil, nil
}

func (c *memCache) Set(_ context.Context, key string, value []byte, _ time.Duration) error {
	c.data[key] = value
	return nil
}

// Тестовые данные — по мотивам MockElasticsearchGateway Java-версии.
const (
	idMatveev  = "e22cb9d6-7b8d-4169-83ab-9c900f1823dd"
	idGrishin  = "6b93599a-d476-4644-9354-5429b1d0f216"
	idRyabov   = "263a25fc-8d25-4b62-8029-c5311cfdcef4"
	polOsago1  = "709-18-808011-25"
	polKasko1  = "575-16-684482-26"
	polTravel1 = "575-95-556742-26"
	polTravel2 = "797-16-777741-26"
	polOsago2  = "617-72-363319-24"
)

// testMetrics — один экземпляр на пакет: promauto регистрирует метрики
// в глобальном реестре, повторный вызов NewMetrics паникует.
var testMetrics = observability.NewMetrics()

func newTestEngine() *Engine {
	es := &stubES{docs: map[string][]map[string]any{
		"policy": {
			{"policy_id": "p1", "policy_number": polOsago1, "vin": "RYGTS6F9Y9C5K7T7Y", "license_plate": "К951КЕ34", "relation_insurer_ids": []string{idMatveev}},
			{"policy_id": "p2", "policy_number": polKasko1, "relation_insurer_ids": []string{idMatveev}},
			{"policy_id": "p3", "policy_number": polTravel1, "relation_insurer_ids": []string{idRyabov}},
			{"policy_id": "p4", "policy_number": polTravel2, "relation_insurer_ids": []string{idMatveev}},
			{"policy_id": "p5", "policy_number": polOsago2, "relation_insured_ids": []string{idGrishin}},
		},
		"customer": {
			{
				"customer_id": idGrishin,
				"documents": []any{
					map[string]any{"series": "0050", "number": "455623", "doc_type": "passport"},
				},
			},
		},
		"document": {
			{"id": "d1", "object_id": idRyabov, "doc_type": "driver_license", "full_number": "1369594406"},
			{"id": "d2", "object_id": idGrishin, "doc_type": "passport", "full_number": "0050455623"},
		},
	}}

	profileClient := customer.NewEsProfileClient(es)
	registry := []domain.Strategy{
		strategies.NewPolicyByNumberStrategy(es),
		strategies.NewVehicleStrategy(es),
		strategies.NewClientProfileIdStrategy(es),
		strategies.NewCustomerStrategy(profileClient),
		strategies.NewDocumentStrategy(document.NewEsSearcher(es)),
		strategies.NewPolicyByPersonStrategy(es),
	}
	builder := NewPipelineBuilder(registry)
	return NewEngine(builder, newMemCache(), testMetrics, "local")
}

// firstItem декодирует первый элемент блока в map.
func firstItem(t *testing.T, block domain.ResultBlock) map[string]any {
	t.Helper()
	if len(block.Items) == 0 {
		t.Fatal("expected non-empty items")
	}
	var doc map[string]any
	if err := json.Unmarshal(block.Items[0], &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestSearchByPolicyNumber(t *testing.T) {
	engine := newTestEngine()
	resp := engine.Search(context.Background(), domain.SearchRequest{
		QueryID:    "t1",
		Pagination: domain.Pagination{Page: 1, Size: 20},
		SearchKeys: domain.SearchKeys{PolicyNumber: polOsago1},
	})

	block, ok := resp.Results["policy"]
	if !ok {
		t.Fatalf("expected 'policy' block, got %v", resp.Results)
	}
	if block.Total != 1 {
		t.Errorf("expected total=1, got %d", block.Total)
	}
	if got := firstItem(t, block)["policy_number"]; got != polOsago1 {
		t.Errorf("unexpected policy_number: %v", got)
	}
}

func TestSearchByVIN(t *testing.T) {
	engine := newTestEngine()
	resp := engine.Search(context.Background(), domain.SearchRequest{
		QueryID:    "t2",
		Pagination: domain.Pagination{Page: 1, Size: 20},
		SearchKeys: domain.SearchKeys{VIN: "RYGTS6F9Y9C5K7T7Y"},
	})

	block, ok := resp.Results["policy"]
	if !ok {
		t.Fatalf("expected 'policy' block, got %v", resp.Results)
	}
	if block.Total != 1 {
		t.Errorf("expected total=1, got %d", block.Total)
	}
}

func TestSearchByPassportTwoStage(t *testing.T) {
	engine := newTestEngine()
	resp := engine.Search(context.Background(), domain.SearchRequest{
		QueryID:    "t3",
		Pagination: domain.Pagination{Page: 1, Size: 20},
		SearchKeys: domain.SearchKeys{
			PassportNumber: "0050455623",
			PersonRole:     domain.RoleInsured,
		},
	})

	customerBlock, ok := resp.Results["customer"]
	if !ok {
		t.Fatalf("expected 'customer' block, got %v", resp.Results)
	}
	if got := firstItem(t, customerBlock)["customer_id"]; got != idGrishin {
		t.Errorf("unexpected customer_id: %v", got)
	}

	personBlock, ok := resp.Results["policy_by_person"]
	if !ok {
		t.Fatalf("expected 'policy_by_person' block, got %v", resp.Results)
	}
	if personBlock.Total != 1 {
		t.Errorf("expected total=1, got %d", personBlock.Total)
	}
	if got := firstItem(t, personBlock)["policy_number"]; got != polOsago2 {
		t.Errorf("unexpected policy_number: %v", got)
	}
}

func TestSearchByDriverLicenseTwoStage(t *testing.T) {
	engine := newTestEngine()
	resp := engine.Search(context.Background(), domain.SearchRequest{
		QueryID:    "t4",
		Pagination: domain.Pagination{Page: 1, Size: 20},
		SearchKeys: domain.SearchKeys{
			FullNumber: "1369594406",
			PersonRole: domain.RoleInsurer,
		},
	})

	docBlock, ok := resp.Results["document"]
	if !ok {
		t.Fatalf("expected 'document' block, got %v", resp.Results)
	}
	if got := firstItem(t, docBlock)["object_id"]; got != idRyabov {
		t.Errorf("unexpected object_id: %v", got)
	}

	personBlock, ok := resp.Results["policy_by_person"]
	if !ok {
		t.Fatalf("expected 'policy_by_person' block, got %v", resp.Results)
	}
	if personBlock.Total < 1 {
		t.Errorf("expected total >= 1, got %d", personBlock.Total)
	}
}

func TestSearchByClientProfileIdAsInsurer(t *testing.T) {
	engine := newTestEngine()
	resp := engine.Search(context.Background(), domain.SearchRequest{
		QueryID:    "t5",
		Pagination: domain.Pagination{Page: 1, Size: 20},
		SearchKeys: domain.SearchKeys{
			ClientProfileID: idMatveev,
			PersonRole:      domain.RoleInsurer,
		},
	})

	block, ok := resp.Results["policy"]
	if !ok {
		t.Fatalf("expected 'policy' block, got %v", resp.Results)
	}
	if block.Total < 2 {
		t.Errorf("expected total >= 2, got %d", block.Total)
	}
}

func TestTargetCustomerFiltersStrategies(t *testing.T) {
	engine := newTestEngine()
	resp := engine.Search(context.Background(), domain.SearchRequest{
		QueryID:    "t6",
		Pagination: domain.Pagination{Page: 1, Size: 20},
		Target:     domain.TargetCustomer,
		SearchKeys: domain.SearchKeys{PassportNumber: "0050455623"},
	})

	if _, ok := resp.Results["customer"]; !ok {
		t.Fatalf("expected 'customer' block, got %v", resp.Results)
	}
	if _, ok := resp.Results["policy_by_person"]; ok {
		t.Errorf("expected no 'policy_by_person' block for target=CUSTOMER")
	}
}

func TestCacheHitOverridesQueryID(t *testing.T) {
	engine := newTestEngine()
	req := domain.SearchRequest{
		QueryID:    "first",
		Pagination: domain.Pagination{Page: 1, Size: 20},
		SearchKeys: domain.SearchKeys{PolicyNumber: polOsago1},
	}

	first := engine.Search(context.Background(), req)
	req.QueryID = "second"
	second := engine.Search(context.Background(), req)

	if first.Results["policy"].Total != second.Results["policy"].Total {
		t.Errorf("expected identical results from cache, got %d vs %d",
			first.Results["policy"].Total, second.Results["policy"].Total)
	}
	if second.QueryID != "second" {
		t.Errorf("expected queryId override on cache hit, got %q", second.QueryID)
	}
}
