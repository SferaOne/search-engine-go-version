package remote

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"search-engine/internal/domain"
)

// Client — HTTP-клиент к удалённому инстансу search-engine (контур ПДН).
// Запрос уходит на POST {REMOTE_ADDR}/api/v1/search с target=CUSTOMER / DOCUMENT,
// из блочного ответа извлекается соответствующий блок (customer / document).
//
// Реализует customer.ProfileClient и document.Searcher — стратегии
// не знают, работают они с локальным ES или с удалённым контуром.
type Client struct {
	baseURL string
	http    *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 4 * time.Second},
	}
}

// BaseURL — адрес удалённого контура (для логирования при старте).
func (c *Client) BaseURL() string { return c.baseURL }

// SearchByPassport — поиск клиентов по паспорту на удалённом контуре (target=CUSTOMER).
func (c *Client) SearchByPassport(ctx context.Context, queryID, series, number string, pagination domain.Pagination) (domain.ResultBlock, error) {
	req := domain.SearchRequest{
		QueryID: queryID,
		SearchKeys: domain.SearchKeys{
			PassportSeries:     series,
			PassportNumberOnly: number,
		},
		Target:     domain.TargetCustomer,
		Pagination: pagination,
	}
	return c.search(ctx, req, "customer")
}

// SearchByFullNumber — поиск документов по full_number на удалённом контуре (target=DOCUMENT).
func (c *Client) SearchByFullNumber(ctx context.Context, queryID, fullNumber, docType string, pagination domain.Pagination) (domain.ResultBlock, error) {
	req := domain.SearchRequest{
		QueryID: queryID,
		SearchKeys: domain.SearchKeys{
			FullNumber: fullNumber,
			DocType:    docType,
		},
		Target:     domain.TargetDocument,
		Pagination: pagination,
	}
	return c.search(ctx, req, "document")
}

// search выполняет POST /api/v1/search и извлекает блок blockName из ответа.
func (c *Client) search(ctx context.Context, req domain.SearchRequest, blockName string) (domain.ResultBlock, error) {
	if req.QueryID == "" {
		req.QueryID = newQueryID()
	}

	raw, err := json.Marshal(req)
	if err != nil {
		return domain.ResultBlock{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/search", bytes.NewReader(raw))
	if err != nil {
		return domain.ResultBlock{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	log.Printf("[DEBUG] remote: POST %s target=%s body=%s", httpReq.URL, req.Target, raw)

	resp, err := c.http.Do(httpReq) //nolint:bodyclose // закрывается через defer ниже
	if err != nil {
		return domain.ResultBlock{}, fmt.Errorf("remote: %w", err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			log.Printf("[DEBUG] remote: close body: %v", cerr)
		}
	}()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return domain.ResultBlock{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return domain.ResultBlock{}, fmt.Errorf("remote: status %d: %s", resp.StatusCode, body)
	}

	var searchResp domain.SearchResponse
	if err := json.Unmarshal(body, &searchResp); err != nil {
		return domain.ResultBlock{}, err
	}

	block, ok := searchResp.Results[blockName]
	if !ok {
		log.Printf("[DEBUG] remote: no '%s' block in response", blockName)
		return domain.ResultBlock{}, nil
	}
	return block, nil
}

// newQueryID — fallback queryId, если запрос пришёл без него
// (на удалённом контуре queryId обязателен).
func newQueryID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("remote-%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
