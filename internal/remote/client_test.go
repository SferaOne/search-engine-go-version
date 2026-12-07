package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"search-engine/internal/domain"
)

// Стаб удалённого контура ПДН: принимает /api/v1/search с target
// и возвращает блочный ответ, как настоящий search-engine.
func stubRemote(t *testing.T, check func(t *testing.T, req domain.SearchRequest)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/search" || r.Method != http.MethodPost {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		var req domain.SearchRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		check(t, req)

		blockName := "customer"
		if req.Target == domain.TargetDocument {
			blockName = "document"
		}
		resp := domain.SearchResponse{
			QueryID: req.QueryID,
			Results: map[string]domain.ResultBlock{
				blockName: {
					Total: 1,
					Page:  req.Pagination.Page,
					Size:  req.Pagination.Size,
					Items: []json.RawMessage{[]byte(`{"id":"x1"}`)},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSearchByPassportSendsTargetCustomer(t *testing.T) {
	srv := stubRemote(t, func(t *testing.T, req domain.SearchRequest) {
		if req.QueryID != "q-1" {
			t.Errorf("unexpected queryId: %q", req.QueryID)
		}
		if req.Target != domain.TargetCustomer {
			t.Errorf("expected target=CUSTOMER, got %q", req.Target)
		}
		if req.SearchKeys.PassportSeries != "0050" || req.SearchKeys.PassportNumberOnly != "455623" {
			t.Errorf("unexpected passport keys: %+v", req.SearchKeys)
		}
		if req.Pagination.Page != 1 || req.Pagination.Size != 20 {
			t.Errorf("unexpected pagination: %+v", req.Pagination)
		}
	})

	client := NewClient(srv.URL)
	block, err := client.SearchByPassport(context.Background(), "q-1", "0050", "455623", domain.Pagination{Page: 1, Size: 20})
	if err != nil {
		t.Fatal(err)
	}
	if block.Total != 1 || len(block.Items) != 1 {
		t.Errorf("unexpected block: %+v", block)
	}
}

func TestSearchByFullNumberSendsTargetDocument(t *testing.T) {
	srv := stubRemote(t, func(t *testing.T, req domain.SearchRequest) {
		if req.Target != domain.TargetDocument {
			t.Errorf("expected target=DOCUMENT, got %q", req.Target)
		}
		if req.SearchKeys.FullNumber != "1369594406" || req.SearchKeys.DocType != "driver_license" {
			t.Errorf("unexpected search keys: %+v", req.SearchKeys)
		}
	})

	client := NewClient(srv.URL)
	block, err := client.SearchByFullNumber(context.Background(), "q-2", "1369594406", "driver_license", domain.Pagination{Page: 1, Size: 20})
	if err != nil {
		t.Fatal(err)
	}
	if block.Total != 1 {
		t.Errorf("unexpected block: %+v", block)
	}
}

func TestMissingBlockReturnsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(domain.SearchResponse{QueryID: "q-3", Results: map[string]domain.ResultBlock{}})
	}))
	t.Cleanup(srv.Close)

	client := NewClient(srv.URL)
	block, err := client.SearchByPassport(context.Background(), "q-3", "0050", "455623", domain.Pagination{Page: 1, Size: 20})
	if err != nil {
		t.Fatal(err)
	}
	if block.Total != 0 || len(block.Items) != 0 {
		t.Errorf("expected empty block, got %+v", block)
	}
}

func TestRemoteErrorPropagates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	client := NewClient(srv.URL)
	if _, err := client.SearchByPassport(context.Background(), "q-4", "0050", "455623", domain.Pagination{Page: 1, Size: 20}); err == nil {
		t.Fatal("expected error for remote 500")
	}
}
