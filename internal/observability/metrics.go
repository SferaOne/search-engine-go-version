package observability

import (
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

type Metrics struct {
	requestsTotal    prometheus.Counter
	latencyHistogram prometheus.Histogram
	cacheHits        prometheus.Counter
	cacheMisses      prometheus.Counter
	errorsTotal      prometheus.Counter
}

func NewMetrics() *Metrics {
	return &Metrics{
		requestsTotal: promauto.NewCounter(prometheus.CounterOpts{
			Name: "search_requests_total",
			Help: "Total number of search requests",
		}),
		latencyHistogram: promauto.NewHistogram(prometheus.HistogramOpts{
			Name:    "search_latency_seconds",
			Help:    "Request latency in seconds",
			Buckets: prometheus.DefBuckets,
		}),
		cacheHits: promauto.NewCounter(prometheus.CounterOpts{
			Name: "search_cache_hits_total",
			Help: "Total number of cache hits",
		}),
		cacheMisses: promauto.NewCounter(prometheus.CounterOpts{
			Name: "search_cache_misses_total",
			Help: "Total number of cache misses",
		}),
		errorsTotal: promauto.NewCounter(prometheus.CounterOpts{
			Name: "search_errors_total",
			Help: "Total number of errors",
		}),
	}
}

func (m *Metrics) IncRequest()              { m.requestsTotal.Inc() }
func (m *Metrics) IncCacheHit()             { m.cacheHits.Inc() }
func (m *Metrics) IncCacheMiss()            { m.cacheMisses.Inc() }
func (m *Metrics) IncError()                { m.errorsTotal.Inc() }
func (m *Metrics) ObserveLatency(v float64) { m.latencyHistogram.Observe(v) }

func MetricsMiddleware(m *Metrics) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
			next.ServeHTTP(ww, r)
			m.latencyHistogram.Observe(time.Since(start).Seconds())
		})
	}
}

type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}
