package server

import (
	"encoding/json"
	"log"
	"net/http"
	"runtime/debug"

	"search-engine/internal/domain"
	"search-engine/internal/search"
)

type SearchHandler struct {
	engine *search.Engine
	// searchMode — режим работы стратегий customer/document ("local"|"remote").
	// В remote-режиме (изоляция ПДН + proxy) прямой поиск с target=CUSTOMER/DOCUMENT запрещён.
	searchMode string
}

func NewSearchHandler(engine *search.Engine, searchMode string) *SearchHandler {
	return &SearchHandler{engine: engine, searchMode: searchMode}
}

// Search godoc
//
//	@Summary		Поиск по предопределённым ключам
//	@Description	На основе заполненных полей searchKeys автоматически определяются и выполняются поисковые стратегии.
//	@Tags			search
//	@Accept			json
//	@Produce		json
//	@Param			body	body		domain.SearchRequest	true	"Параметры поиска"
//	@Success		200		{object}	domain.SearchResponse
//	@Failure		400		{object}	map[string]string		"Ошибка валидации DTO"
//	@Failure		500		{object}	map[string]string		"internal error"
//	@Router			/api/v1/search [post]
func (h *SearchHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rv := recover(); rv != nil {
			log.Printf("[DEBUG] PANIC in handler: %v\n%s", rv, debug.Stack())
			http.Error(w, `{"error":"internal panic"}`, http.StatusInternalServerError)
		}
	}()

	log.Printf("[DEBUG] handler: received request from %s", r.RemoteAddr)

	var req domain.SearchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("[DEBUG] handler: failed to decode request body: %v", err)
		http.Error(w, `{"error":"invalid json"}`, http.StatusBadRequest)
		return
	}

	if err := validate(&req, h.searchMode); err != nil {
		log.Printf("[DEBUG] handler: validation failed: %v", err)
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
		return
	}

	log.Printf("[DEBUG] handler: decoded request: queryId=%s, target=%s, policyNumber=%s, vin=%s, page=%d, size=%d",
		req.QueryID, req.Target, req.SearchKeys.PolicyNumber, req.SearchKeys.VIN, req.Pagination.Page, req.Pagination.Size)

	resp := h.engine.Search(r.Context(), req)

	log.Printf("[DEBUG] handler: success, queryId=%s, executionTimeMs=%d, resultBlocks=%d",
		resp.QueryID, resp.ExecutionTimeMs, len(resp.Results))

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		log.Printf("[DEBUG] handler: failed to encode response: %v", err)
	}
}

// validate — аналог Bean Validation из Java-версии:
// queryId обязателен, target и personRole — enum, пагинация в допустимых границах.
// В remote-режиме (изоляция ПДН) поиск возможен только по target=POLICY:
// CUSTOMER/DOCUMENT доступны лишь как proxy внутри полного пайплайна.
func validate(req *domain.SearchRequest, searchMode string) error {
	if req.QueryID == "" {
		return errValidation("queryId must not be blank")
	}

	switch req.Target {
	case "", domain.TargetPolicy, domain.TargetCustomer, domain.TargetDocument:
	default:
		return errValidation("target must be one of: POLICY, CUSTOMER, DOCUMENT")
	}

	if searchMode == "remote" && (req.Target == domain.TargetCustomer || req.Target == domain.TargetDocument) {
		return errValidation("target " + string(req.Target) + " is not allowed in remote mode: PDN search is available only via target POLICY")
	}

	switch req.SearchKeys.PersonRole {
	case "", domain.RoleInsurer, domain.RoleInsured, domain.RoleOwner, domain.RoleDriver:
	default:
		return errValidation("personRole must be one of: INSURER, INSURED, OWNER, DRIVER")
	}

	// Дефолты как в Java data class: page=1, size=20.
	if req.Pagination.Page == 0 {
		req.Pagination.Page = 1
	}
	if req.Pagination.Size == 0 {
		req.Pagination.Size = 20
	}
	if req.Pagination.Page < 0 {
		return errValidation("page must be >= 1")
	}
	if req.Pagination.Size < 0 {
		return errValidation("size must be >= 1")
	}
	if req.Pagination.Size > 100 {
		return errValidation("size must be <= 100")
	}

	return nil
}

type validationError string

func (e validationError) Error() string { return string(e) }

func errValidation(msg string) error { return validationError(msg) }
