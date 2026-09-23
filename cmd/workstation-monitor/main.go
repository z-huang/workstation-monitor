// Command workstation-monitor is a Prometheus exporter that reports system
// metrics (CPU, memory, disk, load, network, host) for the local machine.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"workstation-monitor/internal/allowlist"
	"workstation-monitor/internal/collector"
)

func main() {
	var (
		listenAddress    = flag.String("web.listen-address", ":9505", "Address to listen on for HTTP requests. If the host is omitted (e.g. :9505), binds to a private IPv4 address.")
		metricsPath      = flag.String("web.telemetry-path", "/metrics", "Path under which to expose metrics.")
		allowedSourceIPs = flag.String("web.allowed-source-ips", "", "Comma-separated list of allowed client IPs or CIDRs (e.g. 127.0.0.1,10.0.0.0/8). Empty allows all.")
	)
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	addr, err := resolveListenAddress(*listenAddress)
	if err != nil {
		logger.Error("resolve --web.listen-address", "err", err)
		os.Exit(1)
	}

	allowed, err := allowlist.Parse(*allowedSourceIPs)
	if err != nil {
		logger.Error("invalid --web.allowed-source-ips", "err", err)
		os.Exit(1)
	}

	registry := prometheus.NewRegistry()
	registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		collector.New(logger),
	)

	mux := http.NewServeMux()
	mux.Handle(*metricsPath, promhttp.HandlerFor(registry, promhttp.HandlerOpts{Registry: registry}))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html>
<head><title>workstation-monitor</title></head>
<body>
<h1>workstation-monitor</h1>
<p><a href="` + *metricsPath + `">Metrics</a></p>
</body>
</html>`))
	})

	server := &http.Server{
		Addr:    addr,
		Handler: allowed.Middleware(mux),
	}

	go func() {
		logger.Info("starting workstation-monitor",
			"listen_address", addr,
			"metrics_path", *metricsPath,
			"allowed_source_ips", *allowedSourceIPs,
		)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "err", err)
	}
}
