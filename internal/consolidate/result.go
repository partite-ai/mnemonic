package consolidate

import (
	"errors"
	"time"

	"github.com/partite-ai/mnemonic/store"
)

// A Result is what one consolidation pass did.
type Result struct {
	// Facts is how many facts left the pending set, and Refused is how many of
	// those a model or its provider would not take. The reason is recorded on
	// each refused fact, and an application can return them to the set.
	Facts   int
	Refused int

	// Unassigned is how many facts the pass could not consolidate. A fact that no
	// observation takes goes back to the model in a later batch of the same
	// pass, so this counts the facts that were still pending when a whole page
	// of them consolidated nothing, and not every fact a call passed over.
	//
	// Those facts stay pending for the next pass. A model that assigns every
	// fact it is given leaves none.
	Unassigned int

	// Duplicates is how many facts an answer put under an observation that
	// already said what they say. The observation holds them, and its text did
	// not change.
	//
	// Restored is how many facts went back to the pending set because the
	// observation that held them was merged away, split, or written again, and
	// no text written in its place states them. A later batch of the same pass
	// reads them again.
	Duplicates int
	Restored   int

	// Failed is how many facts an answer named actions for that could not be
	// made: an edit whose anchor the text does not hold, or an action on an
	// observation that another fact opened and then lost. Nothing of theirs
	// was written and they are still pending, so a later batch of the same
	// pass reads them again.
	Failed int

	// Split is how many observations a split call took apart. An observation
	// reaches that call by growing past the budget it was given, and a call
	// that decides the observation is one thing fills the budget again.
	Split int

	// Created, Updated and Deleted count the observations that the pass wrote,
	// and Merged counts the near duplicates that a second call folded into an
	// observation that was already there.
	Created int
	Updated int
	Deleted int
	Merged  int

	// Batches is how many batches ran, and Calls how many calls the pass made
	// to the model. Calls is higher than Batches when a batch was split or a
	// near duplicate went to a second call.
	Batches int
	Calls   int

	// Waves is how many waves the pass ran, counting a wave of one batch.
	// OpenBatches is how many of Batches belong to the pass that opens
	// observations, and OpenFacts is how many facts those batches read, so
	// Batches less OpenBatches is what ran inside a wave. A wave of one batch
	// opens its observations in its own call, so a pass whose waves hold one
	// batch each leaves both at zero.
	//
	// WaveTime is how long the batches of the waves took, and OpenTime how long
	// the batches that open observations took. The batches of one wave run
	// together, so WaveTime is what the waves took and not what their batches
	// come to added up. The batches that open observations run one after
	// another, so OpenTime is the serial part of a wave.
	//
	// Two groups run together as well, and their times are added here, so a
	// total over more than one group is more than the clock.
	Waves       int
	OpenBatches int
	OpenFacts   int
	WaveTime    time.Duration
	OpenTime    time.Duration

	// ContendTime is how long the calls that decide a conflictGroup set took,
	// SplitTime how long the calls that ask whether an observation can be
	// split took, and EmbedTime how long the embeddings of a wave took. The
	// calls of each of those run together, so each is the time of that part of
	// a wave and not the time of its calls added up.
	ContendTime time.Duration
	SplitTime   time.Duration
	EmbedTime   time.Duration

	// Input is how many tokens the prompts of the pass came to and Cached how
	// many of those the service read from a cache. Output is how many tokens
	// the answers came to. A provider that reports none of this leaves them
	// zero.
	Input  int
	Cached int
	Output int

	// Tokens is what the batches came to, counting the new facts, the
	// observations and the facts under them of each. A batch that was split
	// counts its halves as well as itself.
	//
	// Oversized is how many of those batches went over the budget because the
	// first fact of the batch brought more than the budget allows on its own.
	// A batch is never cut short of the observations a fact matched, so this is
	// what a budget that is too low for the observations of one fact reads as.
	Tokens    int
	Oversized int

	// Rebuilt is how many observations the pass wrote again because they lost
	// a fact, and Archived how many of those it took away because no fact
	// remained under them.
	//
	// Stale is how many it could not write again. Those keep their mark, and
	// the next pass reads them.
	Rebuilt  int
	Archived int
	Stale    int
}

// add gathers what one batch did into the total of the pass.
func (c *Result) add(o Result) {
	c.Rebuilt += o.Rebuilt
	c.Archived += o.Archived
	c.Stale += o.Stale
	c.Facts += o.Facts
	c.Refused += o.Refused
	c.Unassigned += o.Unassigned
	c.Duplicates += o.Duplicates
	c.Restored += o.Restored
	c.Split += o.Split
	c.Failed += o.Failed
	c.Created += o.Created
	c.Updated += o.Updated
	c.Deleted += o.Deleted
	c.Merged += o.Merged
	c.Batches += o.Batches
	c.Calls += o.Calls
	c.Waves += o.Waves
	c.OpenBatches += o.OpenBatches
	c.OpenFacts += o.OpenFacts
	c.WaveTime += o.WaveTime
	c.OpenTime += o.OpenTime
	c.ContendTime += o.ContendTime
	c.SplitTime += o.SplitTime
	c.EmbedTime += o.EmbedTime
	c.Input += o.Input
	c.Cached += o.Cached
	c.Output += o.Output
	c.Tokens += o.Tokens
	c.Oversized += o.Oversized
}

// ErrNoModel reports a pass on an engine that has no model to run it with: one
// whose config named no model provider, or whose provider answered a selection
// with none. The engine above states that as an error of its own.
var ErrNoModel = errors.New("consolidate: no model")

// counts returns what a pass did, as a store records it.
func (c Result) counts() store.ConsolidationCounts {
	return store.ConsolidationCounts{
		Facts:      c.Facts,
		Refused:    c.Refused,
		Unassigned: c.Unassigned,
		Duplicates: c.Duplicates,
		Restored:   c.Restored,
		Failed:     c.Failed,

		Rebuilt:  c.Rebuilt,
		Archived: c.Archived,
		Stale:    c.Stale,

		Created: c.Created,
		Updated: c.Updated,
		Deleted: c.Deleted,
		Merged:  c.Merged,
		Split:   c.Split,

		Batches:     c.Batches,
		Calls:       c.Calls,
		Waves:       c.Waves,
		OpenBatches: c.OpenBatches,
		OpenFacts:   c.OpenFacts,
		Oversized:   c.Oversized,

		WaveTime:    c.WaveTime,
		OpenTime:    c.OpenTime,
		ContendTime: c.ContendTime,
		SplitTime:   c.SplitTime,
		EmbedTime:   c.EmbedTime,

		Input:  c.Input,
		Cached: c.Cached,
		Output: c.Output,
		Tokens: c.Tokens,
	}
}
