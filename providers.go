package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
	"gopkg.in/yaml.v3"
)

const pluginName = "extra-providers"

type providerSpec struct {
	ID            string   `yaml:"id"`
	Name          string   `yaml:"name"`
	Endpoints     []string `yaml:"endpoints"`
	VerifyPath    string   `yaml:"verify_path"`
	AuthHeader    string   `yaml:"auth_header"`
	AuthPrefix    string   `yaml:"auth_prefix"`
	TrialFallback bool     `yaml:"trial_fallback"`
}

var builtinProviders = map[string]providerSpec{
	"zai": {
		ID:            "zai",
		Name:          "Z.ai / BigModel Coding Plan",
		Endpoints:     []string{"https://api.z.ai/api/coding/paas/v4/chat/completions", "https://open.bigmodel.cn/api/coding/paas/v4/chat/completions"},
		VerifyPath:    "/models",
		AuthHeader:    "Authorization",
		AuthPrefix:    "Bearer ",
		TrialFallback: true,
	},
	"cursor": {
		ID:         "cursor",
		Name:       "Cursor",
		Endpoints:  []string{"https://api2.cursor.sh/v1/chat/completions"},
		VerifyPath: "/models",
		AuthHeader: "Authorization",
		AuthPrefix: "Bearer ",
	},
	"codebuddy": {
		ID:         "codebuddy",
		Name:       "CodeBuddy",
		Endpoints:  []string{"https://www.codebuddy.ai/v1/chat/completions"},
		VerifyPath: "/models",
		AuthHeader: "Authorization",
		AuthPrefix: "Bearer ",
	},
	"accio": {
		ID:         "accio",
		Name:       "Accio",
		Endpoints:  []string{"https://api.accio.work/v1/chat/completions"},
		VerifyPath: "/models",
		AuthHeader: "Authorization",
		AuthPrefix: "Bearer ",
	},
	"qoder": {
		ID:         "qoder",
		Name:       "Qoder",
		Endpoints:  []string{"https://api.qoder.com/v1/chat/completions"},
		VerifyPath: "/models",
		AuthHeader: "Authorization",
		AuthPrefix: "Bearer ",
	},
	"loomy": {
		ID:         "loomy",
		Name:       "Loomy",
		Endpoints:  []string{"https://api.loomy.ai/v1/chat/completions"},
		VerifyPath: "/models",
		AuthHeader: "Authorization",
		AuthPrefix: "Bearer ",
	},
}

type pluginConfig struct {
	Enabled   []string                `yaml:"enabled"`
	Overrides map[string]providerSpec `yaml:"overrides"`
}

func parseConfig(raw []byte) (map[string]providerSpec, error) {
	var cfg pluginConfig
	if len(strings.TrimSpace(string(raw))) > 0 {
		if errUnmarshal := yaml.Unmarshal(raw, &cfg); errUnmarshal != nil {
			return nil, fmt.Errorf("parse extra-providers config: %w", errUnmarshal)
		}
	}
	active := make(map[string]providerSpec, len(builtinProviders))
	if len(cfg.Enabled) == 0 {
		for k, v := range builtinProviders {
			active[k] = v
		}
	} else {
		for _, id := range cfg.Enabled {
			lid := strings.ToLower(strings.TrimSpace(id))
			if spec, ok := builtinProviders[lid]; ok {
				active[lid] = spec
			}
		}
	}
	for id, ov := range cfg.Overrides {
		lid := strings.ToLower(strings.TrimSpace(id))
		base := active[lid]
		if ov.ID != "" {
			base.ID = ov.ID
		} else if base.ID == "" {
			base.ID = lid
		}
		if ov.Name != "" {
			base.Name = ov.Name
		}
		if len(ov.Endpoints) > 0 {
			base.Endpoints = ov.Endpoints
		}
		if ov.AuthHeader != "" {
			base.AuthHeader = ov.AuthHeader
		}
		if ov.AuthPrefix != "" {
			base.AuthPrefix = ov.AuthPrefix
		}
		base.TrialFallback = ov.TrialFallback || base.TrialFallback
		active[lid] = base
	}
	return active, nil
}

type httpDoFunc func(ctx context.Context, req pluginapi.HTTPRequest) (pluginapi.HTTPResponse, error)

type extraProvidersPlugin struct {
	providers map[string]providerSpec
}

// executeWithFallback posts the request across spec.Endpoints (supporting trial-first fallback on 402/404/5xx).
func (p *extraProvidersPlugin) executeWithFallback(
	ctx context.Context,
	providerID string,
	token string,
	body []byte,
	extraHeaders http.Header,
	httpDo httpDoFunc,
) (pluginapi.HTTPResponse, string, error) {
	spec, ok := p.providers[strings.ToLower(strings.TrimSpace(providerID))]
	if !ok || len(spec.Endpoints) == 0 {
		return pluginapi.HTTPResponse{}, "", fmt.Errorf("unknown provider %q", providerID)
	}
	var lastResp pluginapi.HTTPResponse
	var lastErr error
	var lastEndpoint string
	for i, ep := range spec.Endpoints {
		headers := make(http.Header)
		for k, vals := range extraHeaders {
			headers[k] = append([]string(nil), vals...)
		}
		if headers.Get("Content-Type") == "" {
			headers.Set("Content-Type", "application/json")
		}
		if token != "" && spec.AuthHeader != "" {
			headers.Set(spec.AuthHeader, spec.AuthPrefix+token)
		}
		resp, errDo := httpDo(ctx, pluginapi.HTTPRequest{
			Method:  http.MethodPost,
			URL:     ep,
			Headers: headers,
			Body:    body,
		})
		lastResp = resp
		lastErr = errDo
		lastEndpoint = ep
		if errDo == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp, ep, nil
		}
		// Only continue to fallback endpoints when configured or on transient/trial exhaustion errors.
		if i+1 < len(spec.Endpoints) && shouldFallback(spec, errDo, resp.StatusCode) {
			continue
		}
		break
	}
	if lastErr != nil {
		return lastResp, lastEndpoint, lastErr
	}
	return lastResp, lastEndpoint, nil
}

func shouldFallback(spec providerSpec, err error, statusCode int) bool {
	if err != nil {
		return true
	}
	if spec.TrialFallback && (statusCode == http.StatusPaymentRequired || statusCode == http.StatusNotFound || statusCode == http.StatusTooManyRequests) {
		return true
	}
	return statusCode >= 500
}
