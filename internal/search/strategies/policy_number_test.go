package strategies

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"search-engine/internal/domain"
)

// fakeES — in-memory клиент ES для тестов, фильтрует документы
// по term/terms/bool.must (аналог MockElasticsearchGateway из Java-версии).
type fakeES struct {
	docs map[string][]map[string]any
}

func (f *fakeES) Search(_ context.Context, indices []string, query map[string]any, pagination domain.Pagination, _ domain.Sort) (domain.ResultBlock, error) {
	var source []map[string]any
	for _, idx := range indices {
		source = append(source, f.docs[idx]...)
	}

	matched := make([]map[string]any, 0)
	for _, doc := range source {
		if matchesQuery(doc, query) {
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

func matchesQuery(doc map[string]any, query map[string]any) bool {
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
			if !matchesQuery(doc, clause) {
				return false
			}
		}
		return true
	}
	return true
}

// normalizeFieldKey убирает суффикс .keyword для сопоставления с плоскими полями.
func normalizeFieldKey(field string) string {
	const suffix = ".keyword"
	if strings.HasSuffix(field, suffix) {
		return strings.TrimSuffix(field, suffix)
	}
	return field
}

// pathValues достаёт значения по ключу, поддерживая точечные пути
// (documents.series) и вложенные массивы объектов.
func pathValues(doc map[string]any, key string) []any {
	if v, ok := doc[key]; ok {
		return []any{v}
	}
	parts := strings.SplitN(key, ".", 2)
	if len(parts) != 2 {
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

func fieldEquals(doc map[string]any, field string, value any) bool {
	key := normalizeFieldKey(field)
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

func TestPolicyByNumberStrategy(t *testing.T) {
	es := &fakeES{docs: map[string][]map[string]any{
		"policy": {
			{"policy_id": "p1", "policy_number": "709-18-808011-25"},
		},
	}}

	strategy := NewPolicyByNumberStrategy(es)
	req := domain.SearchRequest{
		QueryID:    "t1",
		Pagination: domain.Pagination{Page: 1, Size: 20},
		SearchKeys: domain.SearchKeys{PolicyNumber: "709-18-808011-25"},
	}

	if !strategy.CanHandle(req) {
		t.Fatal("expected CanHandle=true")
	}

	block, err := strategy.Execute(context.Background(), &domain.SearchContext{Request: req})
	if err != nil {
		t.Fatal(err)
	}
	if strategy.BlockName() != "policy" {
		t.Errorf("expected block name 'policy', got %q", strategy.BlockName())
	}
	if block.Total != 1 {
		t.Errorf("expected total=1, got %d", block.Total)
	}
	if len(block.Items) != 1 {
		t.Errorf("expected 1 item, got %d", len(block.Items))
	}
	var doc map[string]any
	if err := json.Unmarshal(block.Items[0], &doc); err != nil {
		t.Fatal(err)
	}
	if doc["policy_number"] != "709-18-808011-25" {
		t.Errorf("unexpected policy_number: %v", doc["policy_number"])
	}
}
