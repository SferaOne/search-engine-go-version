package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultsWhenNoFile(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	want := defaults()
	if cfg != want {
		t.Errorf("expected defaults %+v, got %+v", want, cfg)
	}
}

func TestLoadFromFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	yaml := `
http_addr: ":9090"
es_addr: "http://es:9200"
redis_addr: "redis:6379"
search_mode: "remote"
remote_addr: "http://pdn:5671"
`
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		HTTPAddr:   ":9090",
		ESAddr:     "http://es:9200",
		RedisAddr:  "redis:6379",
		SearchMode: "remote",
		RemoteAddr: "http://pdn:5671",
	}
	if cfg != want {
		t.Errorf("expected %+v, got %+v", want, cfg)
	}
}

func TestFileOverridesDefaultsPartially(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("search_mode: remote\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SearchMode != "remote" {
		t.Errorf("expected search_mode=remote, got %q", cfg.SearchMode)
	}
	if cfg.RemoteAddr != defaults().RemoteAddr {
		t.Errorf("expected remote_addr default, got %q", cfg.RemoteAddr)
	}
}

func TestEnvOverridesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("search_mode: local\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SEARCH_MODE", "remote")
	t.Setenv("REMOTE_ADDR", "http://override:5671")

	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SearchMode != "remote" {
		t.Errorf("expected env to override search_mode, got %q", cfg.SearchMode)
	}
	if cfg.RemoteAddr != "http://override:5671" {
		t.Errorf("expected env to override remote_addr, got %q", cfg.RemoteAddr)
	}
}

func TestInvalidYAMLIsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("http_addr: [unclosed"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(path); err == nil {
		t.Fatal("expected parse error for invalid yaml")
	}
}

func TestEmptyPathUsesDefaultsAndEnv(t *testing.T) {
	t.Setenv("HTTP_ADDR", ":7070")

	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":7070" {
		t.Errorf("expected env override, got %q", cfg.HTTPAddr)
	}
}
