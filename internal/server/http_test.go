package server

import (
	"testing"

	"search-engine/internal/domain"
)

func TestValidateTargetInLocalMode(t *testing.T) {
	for _, target := range []domain.SearchTarget{"", domain.TargetPolicy, domain.TargetCustomer, domain.TargetDocument} {
		req := &domain.SearchRequest{QueryID: "q-1", Target: target}
		if err := validate(req, "local"); err != nil {
			t.Errorf("target=%q: unexpected error: %v", target, err)
		}
	}
}

func TestValidateRejectsDirectPDNTargetsInRemoteMode(t *testing.T) {
	for _, target := range []domain.SearchTarget{domain.TargetCustomer, domain.TargetDocument} {
		req := &domain.SearchRequest{QueryID: "q-1", Target: target}
		err := validate(req, "remote")
		if err == nil {
			t.Errorf("target=%q: expected rejection in remote mode", target)
			continue
		}
		want := "target " + string(target) + " is not allowed in remote mode"
		if len(err.Error()) < len(want) || err.Error()[:len(want)] != want {
			t.Errorf("target=%q: unexpected error: %v", target, err)
		}
	}
}

func TestValidateAllowsPolicyTargetInRemoteMode(t *testing.T) {
	for _, target := range []domain.SearchTarget{"", domain.TargetPolicy} {
		req := &domain.SearchRequest{QueryID: "q-1", Target: target}
		if err := validate(req, "remote"); err != nil {
			t.Errorf("target=%q: unexpected error: %v", target, err)
		}
	}
}

func TestValidateBasics(t *testing.T) {
	if err := validate(&domain.SearchRequest{}, "local"); err == nil {
		t.Error("expected error for blank queryId")
	}
	req := &domain.SearchRequest{QueryID: "q-1", Target: "UNKNOWN"}
	if err := validate(req, "local"); err == nil {
		t.Error("expected error for unknown target")
	}
	req = &domain.SearchRequest{QueryID: "q-1", SearchKeys: domain.SearchKeys{PersonRole: "BOSS"}}
	if err := validate(req, "local"); err == nil {
		t.Error("expected error for unknown personRole")
	}
}
