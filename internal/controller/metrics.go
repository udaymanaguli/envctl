package controller

import (
	"github.com/prometheus/client_golang/prometheus"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

var (
	createdTotal = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "envctl_environments_created_total",
		Help: "Environments accepted by the controller.",
	})
	deletedTotal = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "envctl_environments_deleted_total",
		Help: "Environments fully cleaned up (TTL expiry or manual delete).",
	})
	reconcileErrors = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "envctl_reconcile_errors_total",
		Help: "Reconcile attempts that returned an error.",
	})
	environmentsGauge = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "envctl_environments",
		Help: "Current number of environments by phase.",
	}, []string{"phase"})
)

func init() {
	metrics.Registry.MustRegister(createdTotal, deletedTotal, reconcileErrors, environmentsGauge)
}
