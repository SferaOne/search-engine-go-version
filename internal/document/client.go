package document

import (
	"context"
	"log"
	"strings"

	"search-engine/internal/domain"
	"search-engine/internal/elasticsearch"
)

// Searcher — поиск документов (ВУ, паспорт и др.) по full_number (+ doc_type).
type Searcher interface {
	SearchByFullNumber(ctx context.Context, queryID, fullNumber, docType string, pagination domain.Pagination) (domain.ResultBlock, error)
}

// EsSearcher — реализация через индекс document.
type EsSearcher struct {
	es elasticsearch.Client
}

func NewEsSearcher(es elasticsearch.Client) *EsSearcher {
	return &EsSearcher{es: es}
}

func (s *EsSearcher) SearchByFullNumber(ctx context.Context, queryID, fullNumber, docType string, pagination domain.Pagination) (domain.ResultBlock, error) {
	fullNumber = strings.ReplaceAll(fullNumber, " ", "")

	log.Printf("[DEBUG] EsSearcher: queryId=%s, fullNumber=%s, docType=%s", queryID, fullNumber, docType)

	must := []map[string]any{
		{"term": map[string]any{"full_number.keyword": fullNumber}},
	}
	if docType != "" {
		must = append(must, map[string]any{
			"term": map[string]any{"doc_type.keyword": docType},
		})
	}

	var query map[string]any
	if len(must) == 1 {
		query = must[0]
	} else {
		query = map[string]any{"bool": map[string]any{"must": must}}
	}

	return s.es.Search(ctx, []string{"document"}, query, pagination, domain.Sort{})
}
