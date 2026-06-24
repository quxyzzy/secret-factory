package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"strconv"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	crtmetrics "sigs.k8s.io/controller-runtime/pkg/metrics"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
	"github.com/quxyzzy/secret-factory/internal/config"
	"github.com/quxyzzy/secret-factory/internal/controller"
	"github.com/quxyzzy/secret-factory/internal/provider"
)

var scheme = runtime.NewScheme()

func init() {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(secretfactoryv1alpha1.AddToScheme(scheme))
}

func main() {
	var configPath string
	var mode string
	var socketPath string
	var trustDomain string
	var providerFileMode string

	flag.StringVar(&configPath, "config", "", "Path to controller config file")
	flag.StringVar(&mode, "mode", "controller", "Run mode: controller or provider")
	flag.StringVar(&socketPath, "socket", "/provider/secretfactory.sock", "Provider Unix socket path")
	flag.StringVar(&trustDomain, "trust-domain", "cluster.local", "SPIFFE trust domain")
	flag.StringVar(&providerFileMode, "provider-file-mode", "0400", "File mode for provider-mounted secret files (octal, e.g. 0400 or 0440)")
	flag.Parse()

	ctrl.SetLogger(zap.New(zap.UseDevMode(false)))
	logger := ctrl.Log.WithName("setup")

	// Provider mode: gRPC server for Secrets Store CSI Driver
	if mode == "provider" {
		fileMode, err := parseFileMode(providerFileMode)
		if err != nil {
			logger.Error(err, "invalid provider file mode", "value", providerFileMode)
			os.Exit(1)
		}

		providerScheme := runtime.NewScheme()
		utilruntime.Must(corev1.AddToScheme(providerScheme))
		utilruntime.Must(secretfactoryv1alpha1.AddToScheme(providerScheme))

		k8sClient, err := client.New(ctrl.GetConfigOrDie(), client.Options{Scheme: providerScheme})
		if err != nil {
			logger.Error(err, "unable to create k8s client for provider")
			os.Exit(1)
		}

		p := &provider.SecretFactoryProvider{
			Client:      k8sClient,
			TrustDomain: trustDomain,
			FileMode:    fileMode,
		}

		// Serve Prometheus metrics alongside the gRPC socket
		go func() {
			mux := http.NewServeMux()
			mux.Handle("/metrics", promhttp.HandlerFor(crtmetrics.Registry, promhttp.HandlerOpts{}))
			if err := http.ListenAndServe(":8080", mux); err != nil {
				logger.Error(err, "provider metrics server failed")
			}
		}()

		logger.Info("starting provider", "socket", socketPath, "trustDomain", trustDomain, "fileMode", fmt.Sprintf("%#o", fileMode))
		if err := provider.Serve(socketPath, p); err != nil {
			logger.Error(err, "provider server failed")
			os.Exit(1)
		}
		return
	}

	// Controller mode: standard operator
	cfg, err := config.Load(configPath)
	if err != nil {
		logger.Error(err, "unable to load config")
		os.Exit(1)
	}

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		HealthProbeBindAddress: cfg.HealthProbeBindAddress,
		Metrics:                metricsserver.Options{BindAddress: cfg.MetricsBindAddress},
		LeaderElection:         cfg.LeaderElection,
		LeaderElectionID:       "secretfactory.io",
	})
	if err != nil {
		logger.Error(err, "unable to create manager")
		os.Exit(1)
	}

	reconciler := &controller.SecretClaimReconciler{
		Client:            mgr.GetClient(),
		Scheme:            mgr.GetScheme(),
		AllowedNamespaces: cfg.AllowedNamespaces,
	}
	if err := reconciler.SetupWithManager(mgr); err != nil {
		logger.Error(err, "unable to setup controller")
		os.Exit(1)
	}

	if err = (&controller.SecretClassReconciler{
		Client: mgr.GetClient(),
		Scheme: mgr.GetScheme(),
	}).SetupWithManager(mgr); err != nil {
		logger.Error(err, "unable to create controller", "controller", "SecretClass")
		os.Exit(1)
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		logger.Error(err, "unable to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		logger.Error(err, "unable to set up ready check")
		os.Exit(1)
	}

	logger.Info("starting manager",
		"metricsAddr", cfg.MetricsBindAddress,
		"healthAddr", cfg.HealthProbeBindAddress,
		"leaderElection", cfg.LeaderElection,
		"allowedNamespaces", cfg.AllowedNamespaces,
	)
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		logger.Error(err, "manager exited with error")
		os.Exit(1)
	}
}

func parseFileMode(raw string) (int32, error) {
	mode, err := strconv.ParseUint(raw, 8, 32)
	if err != nil {
		return 0, fmt.Errorf("parse %q: %w", raw, err)
	}
	if mode > 0o777 {
		return 0, fmt.Errorf("mode %q out of range", raw)
	}
	return int32(mode), nil
}
