package memstate

import (
	"math"
	"regexp"

	"golang.org/x/crypto/blake2b"
)

var semanticTokenRe = regexp.MustCompile(`[a-z0-9]+`)

// HashingEmbedder hashes word tokens and character n-grams into a fixed-dimensional
// unit vector. It is deterministic, tiny, and has no dependencies beyond blake2b.
type HashingEmbedder struct {
	Dim        int
	MinN       int
	MaxN       int
	WordWeight float64
}

// NewHashingEmbedder returns a HashingEmbedder with sensible defaults.
func NewHashingEmbedder() *HashingEmbedder {
	return &HashingEmbedder{
		Dim:        512,
		MinN:       3,
		MaxN:       5,
		WordWeight: 2.0,
	}
}

// Embed maps text to a 512-dimensional unit vector.
func (h *HashingEmbedder) Embed(text string) []float64 {
	vec := make([]float64, h.Dim)
	for _, token := range semanticTokenRe.FindAllString(text, -1) {
		h.bump(vec, "w:"+token, h.WordWeight)
		padded := "#" + token + "#"
		for n := h.MinN; n <= h.MaxN; n++ {
			for i := 0; i <= len(padded)-n; i++ {
				h.bump(vec, padded[i:i+n], 1.0)
			}
		}
	}
	norm := 0.0
	for _, v := range vec {
		norm += v * v
	}
	norm = math.Sqrt(norm)
	if norm > 0 {
		inv := 1.0 / norm
		for i := range vec {
			vec[i] *= inv
		}
	}
	return vec
}

func (h *HashingEmbedder) bump(vec []float64, key string, weight float64) {
	// Python uses blake2b(data, digest_size=8) — an 8-byte output blake2b hash.
	hh, _ := blake2b.New(8, nil)
	hh.Write([]byte(key))
	digest := hh.Sum(nil)

	index := uint32(digest[0])<<24 | uint32(digest[1])<<16 | uint32(digest[2])<<8 | uint32(digest[3])
	idx := int(index % uint32(h.Dim))
	sign := 1.0
	if digest[4]%2 != 0 {
		sign = -1.0
	}
	vec[idx] += sign * weight
}
