package elasticsearch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	es "github.com/elastic/go-elasticsearch/v8"

	"search-engine/internal/domain"
)

// Client — шлюз к Elasticsearch.
// Стратегии передают только DSL-запрос (term/terms/bool),
// клиент добавляет from/size/sort и возвращает готовый ResultBlock.
type Client interface {
	Search(ctx context.Context, indices []string, query map[string]any, pagination domain.Pagination, sort domain.Sort) (domain.ResultBlock, error)
}

type client struct {
	es *es.Client
}

func New(addrs []string) (Client, error) {
	cfg := es.Config{
		Addresses:         addrs,
		MaxRetries:        3,
		RetryOnStatus:     []int{502, 503, 504, 429},
		RetryBackoff:      func(i int) time.Duration { return time.Duration(i) * 100 * time.Millisecond },
		EnableMetrics:     true,
		EnableDebugLogger: true,
		Transport: &http.Transport{
			MaxIdleConns:        200,
			MaxIdleConnsPerHost: 50,
			MaxConnsPerHost:     100,
			IdleConnTimeout:     90 * time.Second,
		},
	}
	esClient, err := es.NewClient(cfg)
	if err != nil {
		return nil, err
	}
	log.Printf("[DEBUG] es client created, addrs=%v", addrs)
	return &client{es: esClient}, nil
}

func (c *client) Search(ctx context.Context, indices []string, query map[string]any, pagination domain.Pagination, sort domain.Sort) (domain.ResultBlock, error) {
	from := (pagination.Page - 1) * pagination.Size

	body := map[string]any{
		"query": query,
		"from":  from,
		"size":  pagination.Size,
	}
	if sort.Field != "" {
		// Как в Java-версии: ASC (без учёта регистра) → asc, иначе desc.
		order := "desc"
		if strings.EqualFold(sort.Direction, "ASC") {
			order = "asc"
		}
		body["sort"] = []map[string]any{
			{sort.Field: map[string]any{"order": order}},
		}
	}

	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(body); err != nil {
		return domain.ResultBlock{}, err
	}

	log.Printf("[DEBUG] es.Search: indices=%v, body=%s", indices, buf.String())

	resp, err := c.es.Search(
		c.es.Search.WithContext(ctx),
		c.es.Search.WithIndex(indices...),
		c.es.Search.WithBody(&buf),
		c.es.Search.WithTrackTotalHits(true),
	)
	if err != nil {
		log.Printf("[DEBUG] es.Search: request error: %v", err)
		return domain.ResultBlock{}, err
	}
	defer resp.Body.Close()

	if resp.IsError() {
		body, _ := io.ReadAll(resp.Body)
		log.Printf("[DEBUG] es.Search: error response [%s]: %s", resp.Status(), string(body))
		return domain.ResultBlock{}, fmt.Errorf("es error [%s]: %s", resp.Status(), string(body))
	}

	var result struct {
		Took int64 `json:"took"`
		Hits struct {
			Total struct {
				Value int64 `json:"value"`
			} `json:"total"`
			Hits []struct {
				Index  string          `json:"_index"`
				Source json.RawMessage `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		log.Printf("[DEBUG] es.Search: failed to decode response: %v", err)
		return domain.ResultBlock{}, err
	}

	log.Printf("[DEBUG] es.Search: success, took=%dms, totalHits=%d, hitsCount=%d",
		result.Took, result.Hits.Total.Value, len(result.Hits.Hits))

	block := domain.ResultBlock{
		Total: result.Hits.Total.Value,
		Page:  pagination.Page,
		Size:  pagination.Size,
	}
	for _, hit := range result.Hits.Hits {
		block.Items = append(block.Items, hit.Source)
	}

	return block, nil
}
