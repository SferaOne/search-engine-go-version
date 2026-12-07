package search

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"search-engine/internal/document"
	"search-engine/internal/domain"
	"search-engine/internal/remote"
	"search-engine/internal/search/strategies"
)

// TestRemoteCustomerPipeline — при SEARCH_MODE=remote стратегия customer
// ходит в удалённый контур (target=CUSTOMER), а найденный customer_id
// по-прежнему наполняет PersonIDs для stage 2 (policy_by_person в локальном ES).
func TestRemoteCustomerPipeline(t *testing.T) {
	var gotTarget domain.SearchTarget
	var gotQueryID string

	remoteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req domain.SearchRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode remote request: %v", err)
			return
		}
		gotTarget = req.Target
		gotQueryID = req.QueryID

		resp := domain.SearchResponse{
			QueryID: req.QueryID,
			Results: map[string]domain.ResultBlock{
				"customer": {
					Total: 1, Page: req.Pagination.Page, Size: req.Pagination.Size,
					Items: []json.RawMessage{[]byte(`{"customer_id":"` + idGrishin + `"}`)},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(remoteSrv.Close)

	es := &stubES{docs: map[string][]map[string]any{
		"policy": {
			{"policy_id": "p5", "policy_number": polOsago2, "relation_insured_ids": []string{idGrishin}},
		},
	}}

	builder := NewPipelineBuilder([]domain.Strategy{
		strategies.NewCustomerStrategy(remote.NewClient(remoteSrv.URL)),
		strategies.NewDocumentStrategy(document.NewEsSearcher(es)),
		strategies.NewPolicyByPersonStrategy(es),
	})
	engine := NewEngine(builder, newMemCache(), testMetrics, "remote")

	resp := engine.Search(context.Background(), domain.SearchRequest{
		QueryID:    "remote-1",
		Pagination: domain.Pagination{Page: 1, Size: 20},
		SearchKeys: domain.SearchKeys{PassportNumber: "0050455623", PersonRole: domain.RoleInsured},
	})

	if gotTarget != domain.TargetCustomer {
		t.Errorf("expected remote target=CUSTOMER, got %q", gotTarget)
	}
	if gotQueryID != "remote-1" {
		t.Errorf("expected queryId passthrough, got %q", gotQueryID)
	}

	block, ok := resp.Results["customer"]
	if !ok || block.Total != 1 {
		t.Fatalf("expected 'customer' block with total=1, got %v", resp.Results)
	}
	personBlock, ok := resp.Results["policy_by_person"]
	if !ok {
		t.Fatalf("expected 'policy_by_person' block, got %v", resp.Results)
	}
	if got := firstItem(t, personBlock)["policy_number"]; got != polOsago2 {
		t.Errorf("unexpected policy_number: %v", got)
	}
}
