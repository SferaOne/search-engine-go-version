package strategies

import (
	"context"
	"log"

	"search-engine/internal/domain"
	"search-engine/internal/elasticsearch"
)

// ClientProfileIdStrategy — прямой поиск полисов по UUID персоны
// (insurer_id / relation_*_ids).
type ClientProfileIdStrategy struct {
	es elasticsearch.Client
}

func NewClientProfileIdStrategy(es elasticsearch.Client) *ClientProfileIdStrategy {
	return &ClientProfileIdStrategy{es: es}
}

func (s *ClientProfileIdStrategy) Name() string      { return "client_profile_id" }
func (s *ClientProfileIdStrategy) BlockName() string { return "policy" }

func (s *ClientProfileIdStrategy) CanHandle(req domain.SearchRequest) bool {
	return req.SearchKeys.ClientProfileID != ""
}

func (s *ClientProfileIdStrategy) Execute(ctx context.Context, sc *domain.SearchContext) (*domain.ResultBlock, error) {
	id := sc.Request.SearchKeys.ClientProfileID
	log.Printf("[INFO] [%s] ClientProfileIdStrategy: clientProfileId=%s", sc.Request.QueryID, id)

	// fallback: insurer_id; при наличии personRole — точечное relation-поле
	// (плоские top-level keyword-поля согласно ES_MAPPING_RECOMMENDATIONS.md)
	field := resolvePersonField(sc.Request.SearchKeys.PersonRole)

	query := map[string]any{
		"term": map[string]any{field: id},
	}

	block, err := s.es.Search(ctx, []string{"policy"}, query, sc.Request.Pagination, sc.Request.Sort)
	if err != nil {
		return nil, err
	}
	return &block, nil
}

// resolvePersonField выбирает keyword-поле по personRole (как в Java-версии).
func resolvePersonField(role domain.PersonRole) string {
	switch role {
	case domain.RoleInsurer:
		return "relation_insurer_ids.keyword"
	case domain.RoleInsured:
		return "relation_insured_ids.keyword"
	case domain.RoleOwner:
		return "relation_owner_ids.keyword"
	case domain.RoleDriver:
		return "relation_driver_ids.keyword"
	default:
		return "insurer_id.keyword"
	}
}
