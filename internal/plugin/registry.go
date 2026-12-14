package plugin

import (
	"fmt"
	"sort"
	"strings"
)

// Factory constructs a named ScenarioPlugin instance from its opaque JSON options map.
type Factory func(id string, options map[string]any) (ScenarioPlugin, error)

// Registry stores scenario plugin factories by type name.
// Concrete plugins are registered exclusively at the daemon composition root.
type Registry struct {
	factories map[string]Factory
}

func NewRegistry() *Registry {
	return &Registry{
		factories: make(map[string]Factory),
	}
}

func (r *Registry) Register(pluginType string, factory Factory) error {
	key := strings.ToLower(strings.TrimSpace(pluginType))
	if key == "" {
		return fmt.Errorf("plugin type must not be empty")
	}
	if factory == nil {
		return fmt.Errorf("plugin factory for %q must not be nil", key)
	}
	if _, exists := r.factories[key]; exists {
		return fmt.Errorf("plugin type %q already registered", key)
	}
	r.factories[key] = factory
	return nil
}

func (r *Registry) Has(pluginType string) bool {
	key := strings.ToLower(strings.TrimSpace(pluginType))
	_, ok := r.factories[key]
	return ok
}

func (r *Registry) Create(pluginType, id string, options map[string]any) (ScenarioPlugin, error) {
	key := strings.ToLower(strings.TrimSpace(pluginType))
	factory, ok := r.factories[key]
	if !ok {
		return nil, fmt.Errorf("unknown plugin type %q (registered: %s)", pluginType, strings.Join(r.Types(), ", "))
	}
	return factory(id, options)
}

func (r *Registry) Types() []string {
	out := make([]string, 0, len(r.factories))
	for k := range r.factories {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
