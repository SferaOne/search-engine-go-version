package strategies

import (
	"context"
	"log"

	"search-engine/internal/domain"
	"search-engine/internal/elasticsearch"
)

// PolicyByPersonStrategy — stage 2: поиск полисов по personIds из контекста.
// PersonIDs заполняют CustomerStrategy и/или DocumentStrategy.
//
// Целевое keyword-поле выбирается по personRole (плоские top-level поля
// согласно ES_MAPPING_RECOMMENDATIONS.md):
//
//	INSURER → relation_insurer_ids
//	INSURED → relation_insured_ids
//	OWNER   → relation_owner_ids
//	DRIVER  → relation_driver_ids
//	""      → insurer_id (fallback)
type PolicyByPersonStrategy struct {
	es elasticsearch.Client
}

func NewPolicyByPersonStrategy(es elasticsearch.Client) *PolicyByPersonStrategy {
	return &PolicyByPersonStrategy{es: es}
}

func (s *PolicyByPersonStrategy) Name() string      { return "policy_by_person" }
func (s *PolicyByPersonStrategy) BlockName() string { return "policy_by_person" }

func (s *PolicyByPersonStrategy) CanHandle(req domain.SearchRequest) bool {
	keys := req.SearchKeys
	return keys.PassportNumber != "" ||
		keys.PassportSeries != "" ||
		keys.FullNumber != ""
}

func (s *PolicyByPersonStrategy) Execute(ctx context.Context, sc *domain.SearchContext) (*domain.ResultBlock, error) {
	seen := make(map[string]struct{}, len(sc.PersonIDs))
	ids := make([]string, 0, len(sc.PersonIDs))
	for _, id := range sc.PersonIDs {
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		log.Printf("[INFO] [%s] PolicyByPersonStrategy: no personIds, skip", sc.Request.QueryID)
		return nil, nil
	}

	field := resolvePersonField(sc.Request.SearchKeys.PersonRole)
	log.Printf("[INFO] [%s] PolicyByPersonStrategy: field=%s, ids=%v",
		sc.Request.QueryID, field, ids)

	query := map[string]any{
		"terms": map[string]any{field: ids},
	}

	block, err := s.es.Search(ctx, []string{"policy"}, query, sc.Request.Pagination, sc.Request.Sort)
	if err != nil {
		return nil, err
	}
	return &block, nil
}
