//go:build manifest_node_exporter

package ghostcloudd

import (
	"bytes"
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/manifest-network/manifest-node-exporter/pkg/client"
)

func TestWebsiteCountCollector(t *testing.T) {
	const (
		current = "/liftedinit.ghostcloud.v1.Query/Metas"
		legacy  = "/ghostcloud.ghostcloud.Query/Metas"
		up      = "ghostcloud_deployment_count_grpc_up"
		count   = "ghostcloud_deployment_website_count"
	)
	// Encoded by both Ghostcloud ab649b842763 and v0.3.3. The request asks for
	// one result and the total. The response includes one site and a total of 42.
	request := []byte{0x12, 0x04, 0x18, 0x01, 0x20, 0x01}
	response := []byte{0x0a, 0x06, 0x12, 0x04, 's', 'i', 't', 'e', 0x12, 0x02, 0x10, 0x2a}

	for _, tt := range []struct {
		name      string
		rpcErrors map[string]codes.Code
		response  []byte
		methods   []string
		want      map[string]float64
		wantErr   string
	}{
		{
			name:     "current",
			response: response,
			methods:  []string{current},
			want:     map[string]float64{up: 1, count: 42},
		},
		{
			name:      "legacy",
			rpcErrors: map[string]codes.Code{current: codes.Unimplemented},
			response:  response,
			methods:   []string{current, legacy},
			want:      map[string]float64{up: 1, count: 42},
		},
		{
			name:      "unavailable",
			rpcErrors: map[string]codes.Code{current: codes.Unavailable},
			methods:   []string{current},
			want:      map[string]float64{up: 0},
			wantErr:   "Unavailable",
		},
		{
			name:    "missing pagination",
			methods: []string{current},
			want:    map[string]float64{up: 1},
			wantErr: "Pagination response is nil",
		},
		{
			name:      "both services unimplemented",
			rpcErrors: map[string]codes.Code{current: codes.Unimplemented, legacy: codes.Unimplemented},
			methods:   []string{current, legacy},
			want:      map[string]float64{up: 0},
			wantErr:   "Unimplemented",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var methods []string
			intercept := func(_ context.Context, method string, req, reply any, _ *grpc.ClientConn, _ grpc.UnaryInvoker, _ ...grpc.CallOption) error {
				methods = append(methods, method)
				data, err := proto.Marshal(req.(proto.Message))
				if err != nil || !bytes.Equal(data, request) {
					t.Errorf("unexpected request %x, error %v", data, err)
				}
				if code := tt.rpcErrors[method]; code != codes.OK {
					return status.Error(code, "query failed")
				}
				return proto.Unmarshal(tt.response, reply.(proto.Message))
			}
			conn, err := grpc.NewClient("passthrough:///ghostcloud",
				grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithUnaryInterceptor(intercept))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := conn.Close(); err != nil {
					t.Error(err)
				}
			})
			registry := prometheus.NewPedanticRegistry()
			registry.MustRegister(NewWebsiteCountCollector(&client.GRPCClient{Ctx: t.Context(), Conn: conn}))
			families, err := registry.Gather()
			if tt.wantErr == "" && err != nil {
				t.Fatal(err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("gather error = %v, want %q", err, tt.wantErr)
			}
			if !slices.Equal(methods, tt.methods) {
				t.Errorf("called %v, want %v", methods, tt.methods)
			}
			got := make(map[string]float64)
			for _, family := range families {
				got[family.GetName()] = family.GetMetric()[0].GetGauge().GetValue()
			}
			if !maps.Equal(got, tt.want) {
				t.Errorf("got metrics %v, want %v", got, tt.want)
			}
		})
	}
}
