package utils

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"resty.dev/v3"
)

func TestDoJSONRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`["address"]`))
	}))
	defer server.Close()
	client := resty.New()
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})

	var addresses []string
	if err := DoJSONRequest(client, server.URL, &addresses); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(addresses, []string{"address"}) {
		t.Errorf("unexpected addresses %v", addresses)
	}
	if err := DoJSONRequest(client, server.URL+"/missing", &addresses); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("expected HTTP 404, got %v", err)
	}
}
