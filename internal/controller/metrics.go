package controller

import (
	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

var (
	// secretsTotal counts secrets by status (created, skipped, error)
	secretsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "secretfactory_secrets_total",
			Help: "Total number of secret operations by status",
		},
		[]string{"status"}, // status: created, skipped, error
	)

	// generatorErrors counts generator errors by type
	generatorErrors = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "secretfactory_generator_errors_total",
			Help: "Total generator errors by type",
		},
		[]string{"type"}, // type: random, password, template, copy
	)

	// reconcileDuration tracks reconciliation duration
	reconcileDuration = prometheus.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "secretfactory_reconcile_duration_seconds",
			Help:    "Duration of SecretClaim reconciliation in seconds",
			Buckets: prometheus.DefBuckets,
		},
	)

	// rotationTotal counts secret rotations by claim
	rotationTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "secretfactory_rotation_total",
			Help: "Total number of secret rotations by claim",
		},
		[]string{"claim", "namespace"},
	)

	// rotationDuration tracks rotation operation duration
	rotationDuration = prometheus.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "secretfactory_rotation_duration_seconds",
			Help:    "Duration of secret rotation operations in seconds",
			Buckets: prometheus.DefBuckets,
		},
	)

	// rotationFailures counts rotation failures by reason
	rotationFailures = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "secretfactory_rotation_failures_total",
			Help: "Total rotation failures by claim and reason",
		},
		[]string{"claim", "namespace", "reason"},
	)
)

func init() {
	metrics.Registry.MustRegister(secretsTotal, generatorErrors, reconcileDuration, rotationTotal, rotationDuration, rotationFailures)
}
