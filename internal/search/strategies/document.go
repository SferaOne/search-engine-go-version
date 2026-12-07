package strategies

import (
	"context"
	"encoding/json"
	"log"
	"strings"

	"search-engine/internal/document"
	"search-engine/internal/domain"
)

func unmarshalDoc(item []byte, doc *map[string]any) error {
	return json.Unmarshal(item, doc)
}

// DocumentStrategy — поиск документов (ВУ, паспорт и др.) по full_number.
// Stage 1. Пишет object_id → SearchContext.PersonIDs.
//
// Поиск делегирован document.Searcher: локальный ES или remote-контур ПДН.
type DocumentStrategy struct {
	searcher document.Searcher
}

func NewDocumentStrategy(searcher document.Searcher) *DocumentStrategy {
	return &DocumentStrategy{searcher: searcher}
}

func (s *DocumentStrategy) Name() string      { return "document" }
func (s *DocumentStrategy) BlockName() string { return "document" }

func (s *DocumentStrategy) CanHandle(req domain.SearchRequest) bool {
	return req.SearchKeys.FullNumber != ""
}

func (s *DocumentStrategy) Execute(ctx context.Context, sc *domain.SearchContext) (*domain.ResultBlock, error) {
	fullNumber := strings.ReplaceAll(sc.Request.SearchKeys.FullNumber, " ", "")
	docType := sc.Request.SearchKeys.DocType

	log.Printf("[INFO] [%s] DocumentStrategy: fullNumber=%s, docType=%s",
		sc.Request.QueryID, fullNumber, docType)

	block, err := s.searcher.SearchByFullNumber(ctx, sc.Request.QueryID, fullNumber, docType, sc.Request.Pagination)
	if err != nil {
		return nil, err
	}

	// object_id — связь с персоной (insurer_id / relations.*.id в policy)
	for _, item := range block.Items {
		if id := extractString(item, "object_id"); id != "" {
			sc.AddPersonIDs(id)
		}
	}
	log.Printf("[INFO] [%s] DocumentStrategy: personIds += %v", sc.Request.QueryID, sc.PersonIDs)

	return &block, nil
}
