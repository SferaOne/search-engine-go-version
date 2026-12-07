package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Config — конфигурация сервиса.
// Приоритет значений: переменная окружения → config.yaml → встроенный дефолт.
type Config struct {
	HTTPAddr   string // адрес HTTP-сервера
	ESAddr     string // URL Elasticsearch
	RedisAddr  string // адрес Redis host:port
	SearchMode string // local | remote (контур ПДН)
	RemoteAddr string // базовый URL удалённого search-engine (для remote)
}

// defaults — встроенные значения (совпадают с прежними fallback в main.go).
func defaults() Config {
	return Config{
		HTTPAddr:   ":8080",
		ESAddr:     "http://172.17.0.1:9200",
		RedisAddr:  "172.19.0.1:6379",
		SearchMode: "local",
		RemoteAddr: "http://172.17.0.1:5671",
	}
}

// fileConfig — форма конфигурационного файла YAML.
type fileConfig struct {
	HTTPAddr   string `yaml:"http_addr"`
	ESAddr     string `yaml:"es_addr"`
	RedisAddr  string `yaml:"redis_addr"`
	SearchMode string `yaml:"search_mode"`
	RemoteAddr string `yaml:"remote_addr"`
}

// Load собирает конфигурацию: дефолты → файл (если существует) → окружение.
//
// path пустой или файл не существует — ошибкой не считается:
// работают дефолты и переменные окружения.
// Файл задан явно, но не читается/не парсится — возвращается ошибка.
func Load(path string) (Config, error) {
	cfg := defaults()

	if path != "" {
		raw, err := os.ReadFile(path)
		switch {
		case err == nil:
			var fc fileConfig
			if err := yaml.Unmarshal(raw, &fc); err != nil {
				return Config{}, fmt.Errorf("config: parse %s: %w", path, err)
			}
			applyFile(&cfg, fc)
		case os.IsNotExist(err):
			// файла нет — не ошибка
		default:
			return Config{}, fmt.Errorf("config: read %s: %w", path, err)
		}
	}

	// окружение поверх файла (совместимо с прежними именами переменных)
	override(&cfg.HTTPAddr, "HTTP_ADDR")
	override(&cfg.ESAddr, "ES_ADDR")
	override(&cfg.RedisAddr, "REDIS_ADDR")
	override(&cfg.SearchMode, "SEARCH_MODE")
	override(&cfg.RemoteAddr, "REMOTE_ADDR")

	return cfg, nil
}

func applyFile(cfg *Config, fc fileConfig) {
	if fc.HTTPAddr != "" {
		cfg.HTTPAddr = fc.HTTPAddr
	}
	if fc.ESAddr != "" {
		cfg.ESAddr = fc.ESAddr
	}
	if fc.RedisAddr != "" {
		cfg.RedisAddr = fc.RedisAddr
	}
	if fc.SearchMode != "" {
		cfg.SearchMode = fc.SearchMode
	}
	if fc.RemoteAddr != "" {
		cfg.RemoteAddr = fc.RemoteAddr
	}
}

func override(dst *string, key string) {
	if v := os.Getenv(key); v != "" {
		*dst = v
	}
}
