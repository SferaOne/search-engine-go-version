package customer

import (
	"context"
	"log"

	"search-engine/internal/domain"
	"search-engine/internal/elasticsearch"
)

// ProfileClient — клиент к индексу customer (или отдельному Customer Profile Service).
// MVP делегирует в ElasticsearchGateway; remote-режим — в internal/remote.
type ProfileClient interface {
	SearchByPassport(ctx context.Context, queryID, series, number string, pagination domain.Pagination) (domain.ResultBlock, error)
}

// EsProfileClient — реализация через индекс customer.
type EsProfileClient struct {
	es elasticsearch.Client
}

func NewEsProfileClient(es elasticsearch.Client) *EsProfileClient {
	return &EsProfileClient{es: es}
}

func (c *EsProfileClient) SearchByPassport(ctx context.Context, queryID, series, number string, pagination domain.Pagination) (domain.ResultBlock, error) {
	var must []map[string]any
	if series != "" {
		must = append(must, map[string]any{
			"term": map[string]any{"documents.series": series},
		})
	}
	must = append(must, map[string]any{
		"term": map[string]any{"documents.number": number},
	})

	var query map[string]any
	if len(must) == 1 {
		query = must[0]
	} else {
		query = map[string]any{"bool": map[string]any{"must": must}}
	}

	log.Printf("[DEBUG] EsProfileClient: queryId=%s, series=%q, number=%q", queryID, series, number)

	return c.es.Search(ctx, []string{"customer"}, query, pagination, domain.Sort{})
}
