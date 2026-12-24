package engine

import (
	"encoding/binary"
	"encoding/hex"
	"hash/fnv"
	"math/rand/v2"
	"time"
)

const (
	prngSeedMix       uint64 = 0x9e3779b97f4a7c15
	deterministicYear        = 2026
	deterministicSpan        = 365 * 24 * 60
)

// NewTopicRNG derives a deterministic PRNG stream from (seed, topicName).
// It never reads wall-clock time or global PRNG state.
func NewTopicRNG(seed int64, topicName string) *rand.Rand {
	hash := fnv.New64a()
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], uint64(seed))
	_, _ = hash.Write(buf[:])
	_, _ = hash.Write([]byte(topicName))
	return rand.New(rand.NewPCG(uint64(seed)^prngSeedMix, hash.Sum64()))
}

// DeterministicHex returns byteLen*2 lowercase hex characters derived from rng.
func DeterministicHex(rng *rand.Rand, byteLen int) string {
	if byteLen <= 0 {
		return ""
	}
	raw := make([]byte, byteLen)
	for offset := 0; offset < byteLen; offset += 8 {
		var chunk [8]byte
		binary.LittleEndian.PutUint64(chunk[:], rng.Uint64())
		copy(raw[offset:], chunk[:])
	}
	return hex.EncodeToString(raw)
}

// DeterministicAPIKey generates a deterministic cp_<48-hex> key matching
// compute-pilot/internal/config.GenerateAPIKey()'s exact wire format.
func DeterministicAPIKey(rng *rand.Rand) string {
	return "cp_" + DeterministicHex(rng, 24)
}

// DeterministicSHA256 generates a deterministic 64-character hex digest.
func DeterministicSHA256(rng *rand.Rand) string {
	return DeterministicHex(rng, 32)
}

// DeterministicTimestamp returns a reproducible UTC RFC3339 timestamp derived solely
// from seed and offsetMinutes (never calls time.Now).
func DeterministicTimestamp(seed int64, offsetMinutes int) string {
	base := time.Date(deterministicYear, time.January, 1, 0, 0, 0, 0, time.UTC)
	seedShift := int(uint64(seed) % deterministicSpan)
	totalMinutes := seedShift + offsetMinutes
	return base.Add(time.Duration(totalMinutes) * time.Minute).Format(time.RFC3339)
}
