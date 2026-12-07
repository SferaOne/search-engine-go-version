package strategies

import (
	"context"
	"log"
	"strings"

	"search-engine/internal/customer"
	"search-engine/internal/domain"
)

// CustomerStrategy — поиск клиентов по паспорту (индекс customer).
// Stage 1. Пишет customer_id → SearchContext.PersonIDs.
//
// Поддерживает:
//   - passportNumber целиком ("0050455623" или "0050 455623")
//   - passportSeries + passportNumberOnly по отдельности
type CustomerStrategy struct {
	customerClient customer.ProfileClient
}

func NewCustomerStrategy(customerClient customer.ProfileClient) *CustomerStrategy {
	return &CustomerStrategy{customerClient: customerClient}
}

func (s *CustomerStrategy) Name() string      { return "customer" }
func (s *CustomerStrategy) BlockName() string { return "customer" }

func (s *CustomerStrategy) CanHandle(req domain.SearchRequest) bool {
	keys := req.SearchKeys
	return keys.PassportNumber != "" ||
		(keys.PassportSeries != "" && keys.PassportNumberOnly != "")
}

func (s *CustomerStrategy) Execute(ctx context.Context, sc *domain.SearchContext) (*domain.ResultBlock, error) {
	series, number := resolvePassport(sc.Request.SearchKeys)
	log.Printf("[INFO] [%s] CustomerStrategy: series=%s, number=%s", sc.Request.QueryID, series, number)

	block, err := s.customerClient.SearchByPassport(ctx, sc.Request.QueryID, series, number, sc.Request.Pagination)
	if err != nil {
		return nil, err
	}

	for _, item := range block.Items {
		if id := extractString(item, "customer_id"); id != "" {
			sc.AddPersonIDs(id)
		}
	}
	log.Printf("[INFO] [%s] CustomerStrategy: personIds += %v", sc.Request.QueryID, sc.PersonIDs)

	return &block, nil
}

// resolvePassport возвращает (series, number); если series уже задана — используем её.
func resolvePassport(keys domain.SearchKeys) (string, string) {
	if keys.PassportSeries != "" && keys.PassportNumberOnly != "" {
		return keys.PassportSeries, keys.PassportNumberOnly
	}
	raw := strings.ReplaceAll(keys.PassportNumber, " ", "")
	if len(raw) > 4 {
		return raw[:4], raw[4:]
	}
	return "", raw
}

// extractString достаёт строковое поле из JSON-документа.
func extractString(item []byte, field string) string {
	var doc map[string]any
	if err := unmarshalDoc(item, &doc); err != nil {
		return ""
	}
	if v, ok := doc[field].(string); ok {
		return v
	}
	return ""
}
