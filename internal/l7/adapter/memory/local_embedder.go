package memory

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"
	"runtime"
	"strings"
	"sync"
)

const (
	localEmbedDimension = 128
	localEmbedRevision  = 1
)

// NamedEmbedder optionally exposes the embedding provider label recorded in
// memory/graph.json.
type NamedEmbedder interface {
	Embedder
	ProviderName() string
}

// LocalHashEmbedder is a zero-dependency, deterministic cross-platform
// embedder (macOS and Linux) that projects code identifiers, split
// camelCase/snake_case sub-tokens, and character 3-grams into a normalized
// 128-dimensional vector space.
type LocalHashEmbedder struct{}

func NewLocalHashEmbedder() LocalHashEmbedder { return LocalHashEmbedder{} }

func (LocalHashEmbedder) ProviderName() string { return "local_lexical_vector" }

func (LocalHashEmbedder) Embed(ctx context.Context, texts []string) (int, int, [][]float32, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, nil, err
	}
	if len(texts) == 0 || len(texts) > 100_000 {
		return 0, 0, nil, errors.New("local embedding request is invalid")
	}
	vectors := make([][]float32, len(texts))
	for index, text := range texts {
		vectors[index] = hashEmbed(text)
	}
	return localEmbedRevision, localEmbedDimension, vectors, nil
}

func hashEmbed(text string) []float32 {
	vector := make([]float32, localEmbedDimension)
	tokens := codeTerms(text)
	for _, token := range tokens {
		accumulateFeature(vector, "tok:"+token, 2.0)
		if len(token) >= 3 {
			for i := 0; i+3 <= len(token); i++ {
				accumulateFeature(vector, "tri:"+token[i:i+3], 0.5)
			}
		}
	}
	var norm float64
	for _, value := range vector {
		norm += float64(value) * float64(value)
	}
	if norm > 0 {
		scale := float32(1.0 / math.Sqrt(norm))
		for index := range vector {
			vector[index] *= scale
		}
	}
	return vector
}

func accumulateFeature(vector []float32, feature string, weight float32) {
	sum := sha256.Sum256([]byte(feature))
	bucket := int(binary.BigEndian.Uint32(sum[:4]) % localEmbedDimension)
	sign := float32(1.0)
	if sum[4]&1 == 1 {
		sign = -1.0
	}
	vector[bucket] += sign * weight
}

// FallbackEmbedder attempts primary (such as Apple NaturalLanguage on macOS)
// and falls back transparently to secondary (pure-Go LocalHashEmbedder) when
// primary is unavailable on the current platform or host.
type FallbackEmbedder struct {
	primary      Embedder
	secondary    Embedder
	mu           sync.RWMutex
	lastProvider string
}

func NewFallbackEmbedder(primary, secondary Embedder) *FallbackEmbedder {
	return &FallbackEmbedder{primary: primary, secondary: secondary}
}

// DefaultEmbedder returns an embedder that works on both macOS and Linux:
// on darwin it prefers Apple's native l7-embed helper and falls back to
// LocalHashEmbedder if l7-embed is absent; on Linux it uses LocalHashEmbedder
// directly without spawning a macOS-only binary.
func DefaultEmbedder() *FallbackEmbedder {
	if runtime.GOOS == "darwin" {
		return NewFallbackEmbedder(NewAppleEmbedder(), NewLocalHashEmbedder())
	}
	return NewFallbackEmbedder(nil, NewLocalHashEmbedder())
}

func (embedder *FallbackEmbedder) ProviderName() string {
	embedder.mu.RLock()
	last := embedder.lastProvider
	embedder.mu.RUnlock()
	if last != "" {
		return last
	}
	return embedderProviderName(embedder.secondary)
}

func (embedder *FallbackEmbedder) Embed(ctx context.Context, texts []string) (int, int, [][]float32, error) {
	if embedder.primary != nil {
		revision, dimension, vectors, err := embedder.primary.Embed(ctx, texts)
		if err == nil && revision > 0 && dimension > 0 && len(vectors) == len(texts) {
			embedder.mu.Lock()
			embedder.lastProvider = embedderProviderName(embedder.primary)
			embedder.mu.Unlock()
			return revision, dimension, vectors, nil
		}
	}
	if embedder.secondary == nil {
		return 0, 0, nil, errors.New("no local embedder is configured")
	}
	revision, dimension, vectors, err := embedder.secondary.Embed(ctx, texts)
	if err == nil {
		embedder.mu.Lock()
		embedder.lastProvider = embedderProviderName(embedder.secondary)
		embedder.mu.Unlock()
	}
	return revision, dimension, vectors, err
}

func embedderProviderName(embedder Embedder) string {
	if named, ok := embedder.(NamedEmbedder); ok && strings.TrimSpace(named.ProviderName()) != "" {
		return named.ProviderName()
	}
	return "apple_natural_language"
}
