package presets

import (
	"testing"

	"devtools/eucli-testdata/engine"
	_ "devtools/eucli-testdata/topics/base"
	_ "devtools/eucli-testdata/topics/outputs"
	_ "devtools/eucli-testdata/topics/plugincatalog"
)

func TestRegisteredPresetsResolveCleanly(t *testing.T) {
	for _, tc := range []struct {
		preset     string
		wantTopics []string
	}{
		{
			preset:     BaselineReady,
			wantTopics: []string{engine.BaseTopicName},
		},
		{
			preset:     MultiPluginCatalog,
			wantTopics: []string{engine.BaseTopicName, "plugin-catalog", "sample-outputs"},
		},
	} {
		resolved, plan, err := engine.DefaultRegistry.ResolvePlan(tc.preset, nil)
		if err != nil {
			t.Fatalf("ResolvePlan(%q) failed: %v", tc.preset, err)
		}
		if resolved != tc.preset {
			t.Fatalf("resolved preset=%q want %q", resolved, tc.preset)
		}
		if len(plan) != len(tc.wantTopics) {
			t.Fatalf("preset %q topic count=%d want %d", tc.preset, len(plan), len(tc.wantTopics))
		}
		for i, want := range tc.wantTopics {
			if plan[i].Name() != want {
				t.Fatalf("preset %q topic[%d]=%q want %q", tc.preset, i, plan[i].Name(), want)
			}
		}
	}
}
