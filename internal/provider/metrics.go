package provider

import (
	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

var (
	// mountsTotal counts CSI mount operations by outcome
	mountsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "secretfactory_provider_mounts_total",
			Help: "Total CSI mount requests by outcome",
		},
		[]string{"outcome"}, // outcome: success, denied, error
	)
)

func init() {
	metrics.Registry.MustRegister(mountsTotal)
}
