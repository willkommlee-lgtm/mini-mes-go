package main

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// scansTotal counts scan decisions, split by result (ALLOW / BLOCK).
var scansTotal = promauto.NewCounterVec(
	prometheus.CounterOpts{
		Name: "mes_scans_total",
		Help: "Number of material scans, by decision.",
	},
	[]string{"result"},
)

// scanDuration measures how long POST /scans takes to answer.
var scanDuration = promauto.NewHistogram(
	prometheus.HistogramOpts{
		Name:    "mes_scan_duration_seconds",
		Help:    "Time to validate and answer one scan.",
		Buckets: prometheus.DefBuckets,
	},
)
