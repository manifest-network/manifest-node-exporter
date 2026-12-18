package manifest_node_exporter

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/manifest-network/manifest-node-exporter/pkg"
	"github.com/manifest-network/manifest-node-exporter/pkg/collectors"
	"github.com/manifest-network/manifest-node-exporter/pkg/collectors/autodetect"
	_ "github.com/manifest-network/manifest-node-exporter/pkg/collectors/autodetect/ghostcloudd" // RegisterMonitor the ghostcloudd monitor (side-effect)
	_ "github.com/manifest-network/manifest-node-exporter/pkg/collectors/autodetect/manifestd"   // RegisterMonitor the manifestd monitor (side-effect)
)

// serveCmd represents the serve command
var serveCmd = &cobra.Command{
	Use:   "serve [flags]",
	Short: "Serve Manifest node metrics",
	RunE: func(cmd *cobra.Command, args []string) error {
		if parent := cmd.Parent(); parent != nil && parent.PreRunE != nil {
			if err := parent.PreRunE(parent, args); err != nil {
				return err
			}
		}
		slog.Info("Starting manifest-node-exporter")

		config := pkg.LoadServeConfig()

		rootCtx, rootCancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer rootCancel()

		monitors := autodetect.GetAllMonitors()
		if len(monitors) == 0 {
			return fmt.Errorf("no registered monitors found")
		}

		if config.IpBaseKey == "" {
			slog.Warn("No ipbase API key specified. Skipping GeoIP collection.")
		} else {
			geoIpCollector := collectors.NewGeoIPCollector(config.IpBaseKey, config.StateFile)
			registerCollectors([]prometheus.Collector{geoIpCollector})
		}

		for _, monitor := range monitors {
			startMonitor(rootCtx, monitor, registerCollectors)
		}

		// Setup and start metrics server
		metricsSrv := pkg.NewMetricsServer(config.ListenAddress)
		serverErrChan := metricsSrv.Start()

		// Wait for server errors or shutdown signal
		select {
		case err := <-serverErrChan:
			slog.Error("Metrics server encountered an error", "error", err)
			rootCancel()
			return fmt.Errorf("metrics server failed: %w", err)

		case <-rootCtx.Done():
			slog.Info("Shutdown signal received, initiating graceful shutdown...")
			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer shutdownCancel()

			if err := metricsSrv.Shutdown(shutdownCtx); err != nil {
				slog.Error("Error during graceful shutdown of metrics server", "error", err)
			} else {
				slog.Info("Metrics server has shut down.")
			}
		}

		slog.Info("Application shut down complete.")
		return nil
	},
}

// startMonitor keeps the first scrape complete when the node is already up.
// At boot the process may be missing or have no gRPC listener yet. Retry only
// that monitor in the background so other metrics stay available.
func startMonitor(ctx context.Context, monitor autodetect.ProcessMonitor, register func([]prometheus.Collector)) {
	if ctx.Err() != nil {
		return
	}

	const initialDelay = 15 * time.Second
	log := slog.With("monitor", monitor.Name())
	try := func() bool {
		info, err := monitor.Detect()
		if ctx.Err() != nil {
			return false
		}
		if err != nil {
			log.Warn("Process detection failed", "error", err)
			return false
		}
		if info == nil {
			return false
		}

		found, err := monitor.CollectCollectors(ctx, info)
		if ctx.Err() != nil {
			return false
		}
		if err != nil {
			log.Warn("Collector setup failed", "error", err)
			return false
		}
		log.Info("Monitor discovered, registering collectors", "pid", info.Pid, "count", len(found))
		register(found)
		return true
	}

	if try() || ctx.Err() != nil {
		return
	}
	log.Info("Monitor unavailable, retrying discovery in background", "first_retry_in", initialDelay.String())
	go func() {
		// A host may never run every supported daemon. Back off discovery on those hosts.
		for delay := initialDelay; ; delay = min(delay*2, 5*time.Minute) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
				if ctx.Err() != nil || try() {
					return
				}
			}
		}
	}()
}

// registerCollectors registers the provided Prometheus collectors with the default Prometheus registry.
func registerCollectors(collectors []prometheus.Collector) {
	for _, collector := range collectors {
		collectorType := fmt.Sprintf("%T", collector) // Get type for logging
		if err := prometheus.DefaultRegisterer.Register(collector); err != nil {
			var alreadyRegistered prometheus.AlreadyRegisteredError
			if errors.As(err, &alreadyRegistered) {
				slog.Debug("Collector already registered with Prometheus, skipping registration.", "collector_type", collectorType)
			} else {
				slog.Error("Failed to register collector with Prometheus", "collector_type", collectorType, "error", err)
			}
		} else {
			slog.Info("Successfully registered collector with Prometheus.", "collector_type", collectorType)
		}
	}
}

func init() {
	serveCmd.Flags().String("listen-address", "0.0.0.0:2112", "Address to listen on")
	serveCmd.Flags().String("ipbase-key", "", "IPBase API key to use for GeoIP lookup")
	serveCmd.Flags().String("state-file", "./state.json", "Path to the state file for GeoIP data persistence")

	if err := viper.BindPFlags(serveCmd.Flags()); err != nil {
		slog.Error("Failed to bind serveCmd flags", "error", err)
	}

	RootCmd.AddCommand(serveCmd)
}
