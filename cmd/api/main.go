package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	httpSwagger "github.com/swaggo/http-swagger/v2"

	_ "search-engine/docs"

	"search-engine/internal/cache"
	"search-engine/internal/config"
	"search-engine/internal/customer"
	"search-engine/internal/document"
	"search-engine/internal/domain"
	"search-engine/internal/elasticsearch"
	"search-engine/internal/observability"
	"search-engine/internal/remote"
	"search-engine/internal/search"
	"search-engine/internal/search/strategies"
	"search-engine/internal/server"
)

//	@title			Search Engine API
//	@version		1.0
//	@description	API поискового движка для страховых полисов. Поддерживает поиск по номеру полиса, VIN, ПД, профилю клиента и контактным данным.
//	@termsOfService	http://swagger.io/terms/

//	@contact.name	Support Team
//	@contact.email	support@example.com

//	@license.name	Apache 2.0
//	@license.url	http://www.apache.org/licenses/LICENSE-2.0.html

//	@host		localhost:8080
//	@BasePath	/api/v1

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Printf("[DEBUG] main: starting search-engine")

	metrics := observability.NewMetrics()
	log.Printf("[DEBUG] main: metrics initialized")

	cfg, err := config.Load(getEnv("CONFIG_PATH", "config.yaml"))
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	log.Printf("[INFO] main: config: http_addr=%s es_addr=%s redis_addr=%s search_mode=%s remote_addr=%s",
		cfg.HTTPAddr, cfg.ESAddr, cfg.RedisAddr, cfg.SearchMode, cfg.RemoteAddr)

	log.Printf("[DEBUG] main: connecting to elasticsearch at %s", cfg.ESAddr)
	esClient, err := elasticsearch.New([]string{cfg.ESAddr})
	if err != nil {
		log.Fatalf("elasticsearch: %v", err)
	}
	log.Printf("[DEBUG] main: elasticsearch client created")

	log.Printf("[DEBUG] main: connecting to redis at %s", cfg.RedisAddr)
	redisCache, err := cache.NewRedis(ctx, cfg.RedisAddr)
	if err != nil {
		log.Fatalf("redis: %v", err)
	}
	log.Printf("[DEBUG] main: redis client created")

	customerClient := customer.ProfileClient(customer.NewEsProfileClient(esClient))
	documentSearcher := document.Searcher(document.NewEsSearcher(esClient))

	// search_mode=remote — customer/document уходят на удалённый контур ПДН
	// (remote_addr) с target=CUSTOMER/DOCUMENT.
	if cfg.SearchMode == "remote" {
		remoteClient := remote.NewClient(cfg.RemoteAddr)
		log.Printf("[INFO] main: SEARCH_MODE=remote, remote addr=%s", remoteClient.BaseURL())
		customerClient = remoteClient
		documentSearcher = remoteClient
	}

	strategyRegistry := []domain.Strategy{
		strategies.NewPolicyByNumberStrategy(esClient),
		strategies.NewVehicleStrategy(esClient),
		strategies.NewClientProfileIdStrategy(esClient),
		strategies.NewCustomerStrategy(customerClient),
		strategies.NewDocumentStrategy(documentSearcher),
		strategies.NewPolicyByPersonStrategy(esClient),
	}

	builder := search.NewPipelineBuilder(strategyRegistry)
	engine := search.NewEngine(builder, redisCache, metrics, cfg.SearchMode)

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(5 * time.Second))
	//	r.Use(server.MetricsMiddleware(metrics))

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	r.Get("/metrics", promhttp.Handler().ServeHTTP)

	r.Post("/api/v1/search", server.NewSearchHandler(engine, cfg.SearchMode).ServeHTTP)

	// Swagger
	r.Get("/swagger/*", httpSwagger.Handler(
		httpSwagger.URL("http://localhost:8080/swagger/doc.json"),
	))

	srv := &http.Server{
		Addr:         cfg.HTTPAddr,
		Handler:      r,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 5 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Printf("server listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down gracefully...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("shutdown: %v", err)
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
