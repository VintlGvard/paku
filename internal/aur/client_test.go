package aur

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAURSearch(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/error":
			w.WriteHeader(http.StatusInternalServerError)
		case "/search/badjson":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{not-json`))
		case "/search/rpcerror":
			_, _ = w.Write([]byte(`{"type":"error","error":"Too many results","results":[]}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"resultcount": 1,
				"results": [{"Name": "test-pkg", "Version": "1.0", "NumVotes": 42, "Popularity": 3.14}]
			}`))
		}
	}))
	defer ts.Close()

	client := NewClient()
	client.baseURL = ts.URL
	ctx := context.Background()

	tests := []struct {
		name      string
		query     string
		wantCount int
		wantErr   bool
	}{
		{name: "short query (<2 chars)", query: "a", wantCount: 0, wantErr: false},
		{name: "single unicode character", query: "я"},
		{name: "RPC failure", query: "rpcerror", wantErr: true},
		{name: "empty query", query: "  ", wantCount: 0, wantErr: false},
		{name: "valid search", query: "test", wantCount: 1, wantErr: false},
		{name: "server error 500", query: "error", wantCount: 0, wantErr: true},
		{name: "invalid json response", query: "badjson", wantCount: 0, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := client.Search(ctx, tt.query)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Search(%q) error = %v, wantErr %v", tt.query, err, tt.wantErr)
			}
			if len(res) != tt.wantCount {
				t.Fatalf("Search(%q) got %d results, want %d", tt.query, len(res), tt.wantCount)
			}
			if tt.wantCount > 0 && res[0].Name != "test-pkg" {
				t.Errorf("expected package name test-pkg, got %s", res[0].Name)
			}
		})
	}
}
