package consolidate

import (
	"cmp"
	"math"
	"slices"

	"github.com/partite-ai/mnemonic/store"
)

// nearestFirst orders facts by how near they are in meaning to the oldest of
// them, nearest first. The oldest one leads, so a batch is a stretch of one
// conversation and the facts of it that say the same kind of thing.
//
// A fact whose vector the store does not hold sorts last. It still reaches a
// batch, and it brings no ordering of its own to the batch it goes in.
func nearestFirst(facts []store.Fact, vectors map[store.FactID]store.Embedding) []store.Fact {
	if len(facts) < 3 {
		return facts
	}
	seed, ok := vectors[facts[0].ID]
	if !ok {
		return facts
	}
	near := make(map[store.FactID]float64, len(facts))
	for _, f := range facts[1:] {
		v, ok := vectors[f.ID]
		if !ok {
			near[f.ID] = math.Inf(-1)
			continue
		}
		near[f.ID] = cosine(seed.Vector, v.Vector)
	}
	rest := slices.Clone(facts[1:])
	slices.SortStableFunc(rest, func(a, b store.Fact) int {
		return cmp.Compare(near[b.ID], near[a.ID])
	})
	return append(facts[:1:1], rest...)
}

// chooseWave picks the facts of each batch of one wave, and returns the facts
// it left.
//
// The first batch of a wave seeds on the oldest fact left and takes the facts
// nearest it, which is what one batch of the serial pass takes. Every batch
// after it seeds on the fact furthest from every fact the wave already holds,
// so the batches of one wave are as far apart in meaning as the pool allows.
//
// The batches of a wave do not read each other's writes. Two batches about one
// thing would therefore each write for it, so the wave is built to hold batches
// that are about different things. Seeding on distance builds that directly,
// where a rule that rejects a batch too near another one leaves a wave narrower
// than it asked for.
//
// Nothing here reads the store. The pool holds a page for each batch of the
// wave, so it stays full as the wave takes from it and every seed is chosen
// from the whole of it.
func chooseWave(facts []store.Fact, vectors map[store.FactID]store.Embedding, width, size int) (groups [][]store.Fact, left []store.Fact) {
	taken := make(map[store.FactID]bool, len(facts))

	// closest holds how near each fact is to the nearest fact the wave already
	// holds. The next batch seeds on the smallest of them. A fact whose vector
	// the store does not hold is never a seed, because the batch it seeded
	// could not be ordered.
	closest := make(map[store.FactID]float64, len(facts))
	for _, f := range facts {
		if _, ok := vectors[f.ID]; ok {
			closest[f.ID] = math.Inf(-1)
		} else {
			closest[f.ID] = math.Inf(1)
		}
	}
	takeGroup := func(group []store.Fact) {
		for _, f := range group {
			taken[f.ID] = true
		}
		for _, held := range group {
			hv, ok := vectors[held.ID]
			if !ok {
				continue
			}
			for _, f := range facts {
				if taken[f.ID] {
					continue
				}
				v, ok := vectors[f.ID]
				if !ok {
					continue
				}
				if c := cosine(hv.Vector, v.Vector); c > closest[f.ID] {
					closest[f.ID] = c
				}
			}
		}
	}

	for len(groups) < width {
		pool := make([]store.Fact, 0, len(facts))
		for _, f := range facts {
			if !taken[f.ID] {
				pool = append(pool, f)
			}
		}
		if len(pool) == 0 {
			break
		}
		seed := pool[0]
		if len(groups) > 0 {
			far := math.Inf(1)
			for _, f := range pool {
				if c := closest[f.ID]; c < far {
					far, seed = c, f
				}
			}
		}
		group := nearestFacts(seed, pool, vectors, size)
		takeGroup(group)
		groups = append(groups, group)
	}

	for _, f := range facts {
		if !taken[f.ID] {
			left = append(left, f)
		}
	}
	return groups, left
}

// nearestFacts returns the seed and the facts of the pool nearest it, up to size
// of them together.
func nearestFacts(seed store.Fact, pool []store.Fact, vectors map[store.FactID]store.Embedding, size int) []store.Fact {
	ordered := make([]store.Fact, 0, len(pool))
	ordered = append(ordered, seed)
	for _, f := range pool {
		if f.ID != seed.ID {
			ordered = append(ordered, f)
		}
	}
	ordered = nearestFirst(ordered, vectors)
	return ordered[:min(size, len(ordered))]
}

// cosine is the cosine of the angle between two vectors, and zero when either
// one is empty or has no length.
func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, lenA, lenB float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		lenA += float64(a[i]) * float64(a[i])
		lenB += float64(b[i]) * float64(b[i])
	}
	if lenA == 0 || lenB == 0 {
		return 0
	}
	return dot / (math.Sqrt(lenA) * math.Sqrt(lenB))
}
