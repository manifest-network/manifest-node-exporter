package manifest_node_exporter

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/manifest-network/manifest-node-exporter/pkg/collectors/autodetect"
)

type bootingNode struct {
	attempts      int
	readyAfter    int
	setupFailures int
}

func (*bootingNode) Name() string { return "manifestd" }

func (n *bootingNode) Detect() (*autodetect.ProcessInfo, error) {
	n.attempts++
	if n.attempts <= n.readyAfter {
		if n.attempts == 1 {
			return nil, nil // Process hasn't started.
		}
		return nil, errors.New("manifestd has no listening ports")
	}
	return &autodetect.ProcessInfo{Port: 9090}, nil
}

func (n *bootingNode) CollectCollectors(context.Context, *autodetect.ProcessInfo) ([]prometheus.Collector, error) {
	if n.setupFailures > 0 {
		n.setupFailures--
		return nil, errors.New("gRPC client unavailable")
	}
	return []prometheus.Collector{prometheus.NewGauge(prometheus.GaugeOpts{Name: "test_supply"})}, nil
}

func TestMonitorRecoversAfterLateLedgerStartup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		node := &bootingNode{readyAfter: 2}
		var registrations int
		started := time.Now()
		startMonitor(ctx, node, func(cs []prometheus.Collector) {
			// First retry at 15s finds a process without a listener. The second succeeds.
			if elapsed := time.Since(started); elapsed != 45*time.Second {
				t.Errorf("collectors registered after %v, want 45s", elapsed)
			}
			registrations += len(cs)
		})
		if time.Since(started) != 0 {
			t.Fatal("unavailable node should schedule a retry without blocking startup")
		}

		// A ready monitor must start immediately, independently of the pending one.
		ready := &bootingNode{}
		var immediate int
		startMonitor(ctx, ready, func(cs []prometheus.Collector) { immediate += len(cs) })
		if immediate != 1 || time.Since(started) != 0 {
			t.Fatal("ready monitor missing at startup")
		}
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if registrations != 1 || node.attempts != 3 || ready.attempts != 1 || immediate != 1 {
			t.Fatalf("expected one registration per monitor, got %d and %d after %d and %d attempts",
				registrations, immediate, node.attempts, ready.attempts)
		}
	})
}

func TestMonitorShutdownCancelsDiscovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		node := &bootingNode{readyAfter: 1}
		startMonitor(ctx, node, func([]prometheus.Collector) { t.Error("registered after shutdown") })
		synctest.Wait()
		cancel()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if node.attempts != 1 {
			t.Errorf("detection continued after cancellation: %d attempts", node.attempts)
		}
	})
}

func TestMonitorAlreadyCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	node := &bootingNode{}
	startMonitor(ctx, node, func([]prometheus.Collector) { t.Error("registered after shutdown") })
	if node.attempts != 0 {
		t.Errorf("got %d discovery attempts after cancellation", node.attempts)
	}
}

func TestMonitorRetriesCollectorSetup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		node := &bootingNode{setupFailures: 1}
		var registrations int
		started := time.Now()
		startMonitor(ctx, node, func(cs []prometheus.Collector) {
			if elapsed := time.Since(started); elapsed != 15*time.Second {
				t.Errorf("collectors registered after %v, want 15s", elapsed)
			}
			registrations += len(cs)
		})
		time.Sleep(time.Minute)
		synctest.Wait()
		if registrations != 1 || node.attempts != 2 {
			t.Fatalf("got %d registrations in %d attempts, want one in two", registrations, node.attempts)
		}
	})
}

func TestMonitorRetryDelayCapsAtFiveMinutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		// The final two waits must both hit the cap.
		delays := []time.Duration{
			15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute,
			4 * time.Minute, 5 * time.Minute, 5 * time.Minute,
		}
		node := &bootingNode{readyAfter: len(delays)}
		started := time.Now()
		var registeredAfter time.Duration
		startMonitor(ctx, node, func([]prometheus.Collector) { registeredAfter = time.Since(started) })
		var want time.Duration
		for _, delay := range delays {
			want += delay
		}
		time.Sleep(want)
		synctest.Wait()
		if registeredAfter != want || node.attempts != len(delays)+1 {
			t.Errorf("registered after %v in %d attempts, want %v in %d", registeredAfter, node.attempts, want, len(delays)+1)
		}
	})
}
