package engine

import (
	"context"
	"testing"
)

type stubTopic struct {
	name     string
	category TopicCategory
	desc     string
	fn       func(ctx context.Context, sc *SeedContext) (TopicReport, error)
}

func (s stubTopic) Name() string            { return s.name }
func (s stubTopic) Category() TopicCategory { return s.category }
func (s stubTopic) Description() string     { return s.desc }
func (s stubTopic) Seed(ctx context.Context, sc *SeedContext) (TopicReport, error) {
	if s.fn != nil {
		return s.fn(ctx, sc)
	}
	return TopicReport{Topic: s.name, Summary: "ok"}, nil
}

func TestRegistryResolvePlan(t *testing.T) {
	reg := NewRegistry()
	if err := reg.RegisterTopic(stubTopic{name: BaseTopicName, category: CategoryBase, desc: "base"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterTopic(stubTopic{name: "alpha", category: CategoryCurated, desc: "alpha"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterTopic(stubTopic{name: "beta", category: CategoryCurated, desc: "beta"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterPreset(Preset{Name: DefaultPresetName, Description: "default"}); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterPreset(Preset{Name: "combo", Description: "combo", Topics: []string{"alpha", "beta"}}); err != nil {
		t.Fatal(err)
	}

	// Duplicate topic/preset rejected.
	if err := reg.RegisterTopic(stubTopic{name: "alpha", category: CategoryCurated}); err == nil {
		t.Fatalf("expected duplicate topic error")
	}
	if err := reg.RegisterPreset(Preset{Name: "combo"}); err == nil {
		t.Fatalf("expected duplicate preset error")
	}

	// Empty preset + empty topics defaults to baseline-ready with base topic.
	preset, plan, err := reg.ResolvePlan("", nil)
	if err != nil {
		t.Fatalf("ResolvePlan default failed: %v", err)
	}
	if preset != DefaultPresetName || len(plan) != 1 || plan[0].Name() != BaseTopicName {
		t.Fatalf("unexpected default plan: preset=%q len=%d", preset, len(plan))
	}

	// Preset + overlapping explicit topics deduplicates cleanly with base first.
	preset, plan, err = reg.ResolvePlan("combo", []string{"base", "beta", "alpha"})
	if err != nil {
		t.Fatalf("ResolvePlan combo failed: %v", err)
	}
	if preset != "combo" || len(plan) != 3 {
		t.Fatalf("unexpected combo plan: preset=%q len=%d", preset, len(plan))
	}
	if plan[0].Name() != BaseTopicName || plan[1].Name() != "alpha" || plan[2].Name() != "beta" {
		t.Fatalf("unexpected plan order: %s, %s, %s", plan[0].Name(), plan[1].Name(), plan[2].Name())
	}

	// Unknown preset or topic fails.
	if _, _, err := reg.ResolvePlan("no-such-preset", nil); err == nil {
		t.Fatalf("expected unknown preset error")
	}
	if _, _, err := reg.ResolvePlan("", []string{"no-such-topic"}); err == nil {
		t.Fatalf("expected unknown topic error")
	}
}
