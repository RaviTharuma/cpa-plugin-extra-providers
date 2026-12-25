package main

/*
#include <stdint.h>

extern int32_t cliproxy_plugin_init_v2(void*, void*);
*/
import "C"

import (
	"context"
	"fmt"
	"sync"
	"unsafe"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	wire "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi/v2"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi/v2/native"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

var pluginVersion = "0.1.0"

func main() {}

type abiLifecycleRequest struct {
	ConfigYAML []byte `json:"config_yaml"`
	PluginDir  string `json:"plugin_dir,omitempty"`
}

type abiRegistration struct {
	SchemaVersion uint32             `json:"schema_version"`
	Metadata      pluginapi.Metadata `json:"metadata"`
	Capabilities  abiCapabilities    `json:"capabilities"`
}

type abiCapabilities struct {
	AuthProvider          bool     `json:"auth_provider"`
	Executor              bool     `json:"executor"`
	ExecutorInputFormats  []string `json:"executor_input_formats,omitempty"`
	ExecutorOutputFormats []string `json:"executor_output_formats,omitempty"`
}

type abiExecuteRequest struct {
	Provider       string            `json:"provider"`
	Token          string            `json:"token"`
	Body           []byte            `json:"body"`
	HostCallbackID string            `json:"host_callback_id,omitempty"`
	Headers        map[string][]string `json:"headers,omitempty"`
}

type v2Instance struct {
	mu           sync.RWMutex
	plugin       *extraProvidersPlugin
	shuttingDown bool
	inFlight     sync.WaitGroup
}

//export cliproxy_plugin_init_v2
func cliproxy_plugin_init_v2(host, plugin unsafe.Pointer) C.int32_t {
	inst := &v2Instance{}
	return C.int32_t(native.Init(host, plugin, inst.handleCall, inst.shutdown))
}

func (inst *v2Instance) shutdown() {
	inst.mu.Lock()
	inst.shuttingDown = true
	inst.plugin = nil
	inst.mu.Unlock()
	inst.inFlight.Wait()
}

func (inst *v2Instance) beginCall() (*extraProvidersPlugin, func(), error) {
	inst.mu.RLock()
	defer inst.mu.RUnlock()
	if inst.shuttingDown {
		return nil, nil, fmt.Errorf("%s plugin is shutting down", pluginName)
	}
	if inst.plugin == nil {
		return nil, nil, fmt.Errorf("%s plugin is not registered", pluginName)
	}
	inst.inFlight.Add(1)
	return inst.plugin, inst.inFlight.Done, nil
}

func (inst *v2Instance) handleCall(call *wire.Call) (*wire.Result, error) {
	switch call.Method() {
	case pluginabi.MethodPluginRegister, pluginabi.MethodPluginReconfigure:
		var req abiLifecycleRequest
		if errDecode := call.Borrow(&req); errDecode != nil {
			return nil, errDecode
		}
		providers, errCfg := parseConfig(req.ConfigYAML)
		if errCfg != nil {
			return nil, errCfg
		}
		inst.mu.Lock()
		if inst.shuttingDown {
			inst.mu.Unlock()
			return nil, fmt.Errorf("%s plugin is shutting down", pluginName)
		}
		inst.plugin = &extraProvidersPlugin{providers: providers}
		inst.mu.Unlock()
		return &wire.Result{Data: abiRegistration{
			SchemaVersion: pluginabi.SchemaVersion,
			Metadata: pluginapi.Metadata{
				Name:             pluginName,
				Version:          pluginVersion,
				Author:           "RaviTharuma",
				GitHubRepository: "https://github.com/RaviTharuma/cpa-plugin-extra-providers",
			},
			Capabilities: abiCapabilities{
				AuthProvider:          true,
				Executor:              true,
				ExecutorInputFormats:  []string{"openai"},
				ExecutorOutputFormats: []string{"openai"},
			},
		}}, nil
	case pluginabi.MethodPluginQuiesce:
		return nil, nil
	case pluginabi.MethodAuthIdentifier, pluginabi.MethodExecutorIdentifier:
		p, done, errBegin := inst.beginCall()
		if errBegin != nil {
			return nil, errBegin
		}
		defer done()
		entries := make([]map[string]string, 0, len(p.providers))
		ids := make([]string, 0, len(p.providers))
		for id, spec := range p.providers {
			ids = append(ids, id)
			entries = append(entries, map[string]string{
				"identifier": id,
				"name":       spec.Name,
			})
		}
		return &wire.Result{Data: map[string]any{
			"identifier":  "zai",
			"identifiers": ids,
			"entries":     entries,
		}}, nil
	case pluginabi.MethodExecutorExecute:
		p, done, errBegin := inst.beginCall()
		if errBegin != nil {
			return nil, errBegin
		}
		defer done()
		var req abiExecuteRequest
		if errDecode := call.Borrow(&req); errDecode != nil {
			return nil, errDecode
		}
		hc := call.HostClient()
		httpDo := func(_ context.Context, r pluginapi.HTTPRequest) (pluginapi.HTTPResponse, error) {
			var out pluginapi.HTTPResponse
			errDo := hc.Do(pluginabi.MethodHostHTTPDo, wire.HTTPRequest{
				HostCallbackID: req.HostCallbackID,
				Method:         r.Method,
				URL:            r.URL,
				Headers:        r.Headers,
				Body:           r.Body,
			}, &out, false)
			return out, errDo
		}
		resp, _, errExec := p.executeWithFallback(context.Background(), req.Provider, req.Token, req.Body, req.Headers, httpDo)
		if errExec != nil {
			return nil, errExec
		}
		if resp.StatusCode >= 400 {
			return nil, pluginabi.NewError("upstream_error", string(resp.Body), resp.StatusCode)
		}
		return &wire.Result{Data: map[string]any{"body": resp.Body}}, nil
	default:
		return nil, pluginabi.NewError("unknown_method", "unknown method: "+call.Method())
	}
}
