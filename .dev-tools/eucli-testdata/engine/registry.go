package engine

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

const (
	// BaseTopicName is always executed first for every seed plan.
	BaseTopicName = "base"
	// DefaultPresetName is used when neither --preset nor --topics is supplied.
	DefaultPresetName = "baseline-ready"
)

// Preset is a named, composable combination of topics.
type Preset struct {
	Name        string
	Description string
	Topics      []string
}

// Registry maintains registered topics and presets.
type Registry struct {
	mu      sync.RWMutex
	topics  map[string]Topic
	presets map[string]Preset
}

// NewRegistry returns an initialized Registry with no topics or presets yet.
func NewRegistry() *Registry {
	return &Registry{
		topics:  make(map[string]Topic),
		presets: make(map[string]Preset),
	}
}

// DefaultRegistry is the process-wide registry populated by topic/preset init functions.
var DefaultRegistry = NewRegistry()

// RegisterTopic registers a topic into DefaultRegistry and panics on duplicates.
func RegisterTopic(t Topic) {
	if err := DefaultRegistry.RegisterTopic(t); err != nil {
		panic(err)
	}
}

// RegisterPreset registers a preset into DefaultRegistry and panics on duplicates.
func RegisterPreset(p Preset) {
	if err := DefaultRegistry.RegisterPreset(p); err != nil {
		panic(err)
	}
}

// RegisterTopic registers a topic by unique non-empty name.
func (r *Registry) RegisterTopic(t Topic) error {
	if t == nil {
		return fmt.Errorf("主题不能为空")
	}
	name := strings.TrimSpace(t.Name())
	if name == "" {
		return fmt.Errorf("主题名称不能为空")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.topics[name]; exists {
		return fmt.Errorf("主题重复注册：%s", name)
	}
	r.topics[name] = t
	return nil
}

// RegisterPreset registers a preset by unique non-empty name.
func (r *Registry) RegisterPreset(p Preset) error {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return fmt.Errorf("预设名称不能为空")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.presets[name]; exists {
		return fmt.Errorf("预设重复注册：%s", name)
	}
	cleaned := Preset{
		Name:        name,
		Description: strings.TrimSpace(p.Description),
		Topics:      make([]string, 0, len(p.Topics)),
	}
	for _, topicName := range p.Topics {
		if trimmed := strings.TrimSpace(topicName); trimmed != "" {
			cleaned.Topics = append(cleaned.Topics, trimmed)
		}
	}
	r.presets[name] = cleaned
	return nil
}

// ListTopics returns all registered topics sorted by name (base first).
func (r *Registry) ListTopics() []Topic {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Topic, 0, len(r.topics))
	for _, t := range r.topics {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name() == BaseTopicName {
			return true
		}
		if out[j].Name() == BaseTopicName {
			return false
		}
		return out[i].Name() < out[j].Name()
	})
	return out
}

// ListPresets returns all registered presets sorted by name (DefaultPresetName first).
func (r *Registry) ListPresets() []Preset {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Preset, 0, len(r.presets))
	for _, p := range r.presets {
		out = append(out, Preset{
			Name:        p.Name,
			Description: p.Description,
			Topics:      append([]string(nil), p.Topics...),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == DefaultPresetName {
			return true
		}
		if out[j].Name == DefaultPresetName {
			return false
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// ResolvePlan resolves preset + explicit topic overrides into a deduplicated ordered plan,
// always starting with BaseTopicName.
func (r *Registry) ResolvePlan(presetName string, extraTopics []string) (string, []Topic, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	baseTopic, ok := r.topics[BaseTopicName]
	if !ok {
		return "", nil, fmt.Errorf("未注册必备基底主题 %q", BaseTopicName)
	}

	resolvedPreset := strings.TrimSpace(presetName)
	if resolvedPreset == "" && len(extraTopics) == 0 {
		resolvedPreset = DefaultPresetName
	}

	requested := make([]string, 0, 1+len(extraTopics))
	if resolvedPreset != "" {
		preset, exists := r.presets[resolvedPreset]
		if !exists {
			return "", nil, fmt.Errorf("未知预设：%q", resolvedPreset)
		}
		requested = append(requested, preset.Topics...)
	}
	requested = append(requested, extraTopics...)

	seen := map[string]bool{BaseTopicName: true}
	plan := []Topic{baseTopic}
	for _, raw := range requested {
		name := strings.TrimSpace(raw)
		if name == "" || seen[name] {
			continue
		}
		topic, exists := r.topics[name]
		if !exists {
			return "", nil, fmt.Errorf("未知主题：%q", name)
		}
		seen[name] = true
		plan = append(plan, topic)
	}
	return resolvedPreset, plan, nil
}
