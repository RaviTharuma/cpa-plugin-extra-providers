package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestZaiTrialFirstFallback(t *testing.T) {
	providers, err := parseConfig([]byte(`enabled: [zai, cursor]`))
	if err != nil {
		t.Fatalf("parseConfig failed: %v", err)
	}
	if len(providers) != 2 {
		t.Fatalf("expected 2 enabled providers, got %d", len(providers))
	}
	p := &extraProvidersPlugin{providers: providers}
	var visited []string
	httpDo := func(_ context.Context, req pluginapi.HTTPRequest) (pluginapi.HTTPResponse, error) {
		visited = append(visited, req.URL)
		if len(visited) == 1 {
			return pluginapi.HTTPResponse{StatusCode: http.StatusTooManyRequests, Body: []byte(`{"error":"trial limit"}`)}, nil
		}
		return pluginapi.HTTPResponse{StatusCode: http.StatusOK, Body: []byte(`{"id":"ok"}`)}, nil
	}
	resp, ep, err := p.executeWithFallback(context.Background(), "zai", "tok-123", []byte(`{}`), nil, httpDo)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(visited) != 2 || resp.StatusCode != http.StatusOK || ep != builtinProviders["zai"].Endpoints[1] {
		t.Fatalf("unexpected fallback result: visited=%v status=%d ep=%s", visited, resp.StatusCode, ep)
	}
}
