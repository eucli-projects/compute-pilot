package engine

import (
	"strings"
	"testing"
)

func TestPRNGDeterminismAndTopicIsolation(t *testing.T) {
	r1 := NewTopicRNG(20261211, "base")
	r2 := NewTopicRNG(20261211, "base")
	rOtherTopic := NewTopicRNG(20261211, "plugin-catalog")
	rOtherSeed := NewTopicRNG(20261212, "base")

	key1 := DeterministicAPIKey(r1)
	key2 := DeterministicAPIKey(r2)
	keyOtherTopic := DeterministicAPIKey(rOtherTopic)
	keyOtherSeed := DeterministicAPIKey(rOtherSeed)

	if key1 != key2 {
		t.Fatalf("same seed/topic produced different API keys: %q vs %q", key1, key2)
	}
	if !strings.HasPrefix(key1, "cp_") || len(key1) != 3+48 {
		t.Fatalf("unexpected API key format: %q (len=%d)", key1, len(key1))
	}
	if key1 == keyOtherTopic {
		t.Fatalf("different topics produced identical API key")
	}
	if key1 == keyOtherSeed {
		t.Fatalf("different seeds produced identical API key")
	}

	digest1 := DeterministicSHA256(NewTopicRNG(20261211, "plugin-catalog"))
	digest2 := DeterministicSHA256(NewTopicRNG(20261211, "plugin-catalog"))
	if digest1 != digest2 || len(digest1) != 64 {
		t.Fatalf("invalid or non-deterministic sha256: %q vs %q", digest1, digest2)
	}

	ts1 := DeterministicTimestamp(20261211, 15)
	ts2 := DeterministicTimestamp(20261211, 15)
	ts3 := DeterministicTimestamp(20261211, 30)
	if ts1 != ts2 || ts1 == ts3 {
		t.Fatalf("unexpected deterministic timestamps: %q / %q / %q", ts1, ts2, ts3)
	}
}
