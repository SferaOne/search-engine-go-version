package strategies

import (
	"context"
	"log"

	"search-engine/internal/domain"
	"search-engine/internal/elasticsearch"
)

// PolicyByNumberStrategy — поиск полисов по номеру.
// ES: term policy_number.keyword.
type PolicyByNumberStrategy struct {
	es elasticsearch.Client
}

func NewPolicyByNumberStrategy(es elasticsearch.Client) *PolicyByNumberStrategy {
	return &PolicyByNumberStrategy{es: es}
}

func (s *PolicyByNumberStrategy) Name() string      { return "policy_by_number" }
func (s *PolicyByNumberStrategy) BlockName() string { return "policy" }

func (s *PolicyByNumberStrategy) CanHandle(req domain.SearchRequest) bool {
	return req.SearchKeys.PolicyNumber != ""
}

func (s *PolicyByNumberStrategy) Execute(ctx context.Context, sc *domain.SearchContext) (*domain.ResultBlock, error) {
	number := sc.Request.SearchKeys.PolicyNumber
	log.Printf("[INFO] [%s] PolicyByNumberStrategy: policyNumber=%s", sc.Request.QueryID, number)

	query := map[string]any{
		"term": map[string]any{"policy_number.keyword": number},
	}

	block, err := s.es.Search(ctx, []string{"policy"}, query, sc.Request.Pagination, sc.Request.Sort)
	if err != nil {
		return nil, err
	}
	return &block, nil
}
