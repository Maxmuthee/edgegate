// Package metrics defines what the gateway reports to Prometheus.
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

type Metrics struct {
	Registry  *prometheus.Registry
	Requests  *prometheus.CounterVec
	Duration  *prometheus.HistogramVec
	Upstream  *prometheus.CounterVec
	Cache     *prometheus.CounterVec
	Collapsed prometheus.Counter
	Limited   *prometheus.CounterVec
}

func New() *Metrics {
	m := &Metrics{
		Registry: prometheus.NewRegistry(),
		Requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "edgegate_requests_total", Help: "Requests answered, by route and status code.",
		}, []string{"route", "method", "code"}),
		Duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "edgegate_request_duration_seconds", Help: "Time from request to response at the gateway.",
			// fine buckets at the low end, where cache hits land
			Buckets: []float64{.0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5},
		}, []string{"route"}),
		Upstream: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "edgegate_upstream_requests_total", Help: "Requests actually sent to an orderflow service.",
		}, []string{"route"}),
		Cache: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "edgegate_cache_total", Help: "Response cache lookups by result (hit, miss).",
		}, []string{"result"}),
		Collapsed: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "edgegate_collapsed_total", Help: "Responses served from another caller's in-flight request.",
		}),
		Limited: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "edgegate_rate_limited_total", Help: "Requests rejected with 429, by bucket kind.",
		}, []string{"bucket"}),
	}
	m.Registry.MustRegister(m.Requests, m.Duration, m.Upstream, m.Cache, m.Collapsed, m.Limited,
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return m
}
