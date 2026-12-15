package backend

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

// HTTP request metrics for the Prometheus exporter: counters by
// (method, matched route pattern, status) and duration histograms
// by (method, route pattern). Unmatched paths are bucketed under
// "unmatched" so cardinality stays bounded by the route table
// (never raw URLs).

var httpDurationBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type httpMetricKey struct {
	method  string
	handler string
	code    string
}

type routeObservations struct {
	buckets []uint64 // cumulative counts per bucket (excludes +Inf)
	sum     float64
	count   uint64
}

type httpMetricsCollector struct {
	mu           sync.Mutex
	requests     map[httpMetricKey]uint64
	observations map[string]*routeObservations // key: method\x00handler
}

func newHTTPMetricsCollector() *httpMetricsCollector {
	return &httpMetricsCollector{
		requests:     make(map[httpMetricKey]uint64),
		observations: make(map[string]*routeObservations),
	}
}

func (c *httpMetricsCollector) observe(method, handler string, code int, d time.Duration) {
	if c == nil {
		return
	}
	secs := d.Seconds()
	key := httpMetricKey{method: method, handler: handler, code: strconv.Itoa(code)}
	routeKey := method + "\x00" + handler
	c.mu.Lock()
	defer c.mu.Unlock()
	c.requests[key]++
	obs, ok := c.observations[routeKey]
	if !ok {
		obs = &routeObservations{buckets: make([]uint64, len(httpDurationBuckets))}
		c.observations[routeKey] = obs
	}
	for i, le := range httpDurationBuckets {
		if secs <= le {
			obs.buckets[i]++
		}
	}
	obs.sum += secs
	obs.count++
}

// snapshot returns consistent copies of the counters/histograms for
// one scrape.
func (c *httpMetricsCollector) snapshot() (map[httpMetricKey]uint64, map[string]*routeObservations) {
	c.mu.Lock()
	defer c.mu.Unlock()
	reqCopy := make(map[httpMetricKey]uint64, len(c.requests))
	for k, v := range c.requests {
		reqCopy[k] = v
	}
	obsCopy := make(map[string]*routeObservations, len(c.observations))
	for k, v := range c.observations {
		cp := *v
		cp.buckets = append([]uint64(nil), v.buckets...)
		obsCopy[k] = &cp
	}
	return reqCopy, obsCopy
}

type metricStatusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *metricStatusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// middleware records every request (method, matched route pattern,
// status, duration) for the exporter.
func (c *httpMetricsCollector) middleware(next http.Handler) http.Handler {
	if c == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &metricStatusRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(rec, r)
		handler := r.Pattern
		if handler == "" {
			handler = "unmatched"
		}
		c.observe(r.Method, handler, rec.status, time.Since(start))
	})
}
