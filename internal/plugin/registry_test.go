package plugin

import (
	"context"
	"testing"

	"compute-pilot/internal/protocol"
)

type stubPlugin struct{ id string }

func (s *stubPlugin) Manifest() PluginManifest {
	return PluginManifest{Name: s.id, Type: "stub", Version: "1.0.0"}
}
func (s *stubPlugin) Init(context.Context, HostContext) error       { return nil }
func (s *stubPlugin) Instances() []protocol.InstanceSummary         { return nil }
func (s *stubPlugin) Start(context.Context, protocol.StartRequest) (protocol.InstanceSummary, error) {
	return protocol.InstanceSummary{ID: "inst-1", PluginID: s.id, State: protocol.StateReady}, nil
}
func (s *stubPlugin) Stop(context.Context, string, string) error { return nil }
func (s *stubPlugin) Invoke(context.Context, string, protocol.ActionRequest) (protocol.ActionResponse, error) {
	return protocol.ActionResponse{PluginID: s.id}, nil
}
func (s *stubPlugin) Shutdown(context.Context) error { return nil }

func TestRegistryRegisterAndCreate(t *testing.T) {
	reg := NewRegistry()
	if err := reg.Register("stub", func(id string, _ map[string]any) (ScenarioPlugin, error) {
		return &stubPlugin{id: id}, nil
	}); err != nil {
		t.Fatalf("register failed: %v", err)
	}
	if err := reg.Register("stub", func(id string, _ map[string]any) (ScenarioPlugin, error) {
		return &stubPlugin{id: id}, nil
	}); err == nil {
		t.Fatalf("expected duplicate register error")
	}
	p, err := reg.Create("STUB", "demo", nil)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if p.Manifest().Name != "demo" {
		t.Fatalf("unexpected manifest: %+v", p.Manifest())
	}
	if _, err := reg.Create("missing", "demo", nil); err == nil {
		t.Fatalf("expected error for unknown plugin type")
	}
}
