package store

import "context"

// A GroupRef names one consolidation group of one partition.
type GroupRef struct {
	Partition Partition
	Group     ConsolidationGroup
}

// A ConsolidationWriter queues the passes of one partition.
type ConsolidationWriter interface {
	// QueueConsolidation writes the pass of every group of this partition that
	// holds work, among the scopes given, and returns the groups it read.
	//
	// A group holds work where a fact of it waits for its first pass, and where
	// an observation of it lost a fact. The queue holds one pass for a group,
	// so a group whose pass is already there does not get a second, and comes back
	// with the rest.
	QueueConsolidation(ctx context.Context, scopes []Scope) ([]ConsolidationGroup, error)
}
