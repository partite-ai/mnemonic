package store

import "context"

// A GroupRef names one consolidation group of one partition.
type GroupRef struct {
	Partition Partition
	Group     ConsolidationGroup
}

// A ConsolidationPlanner queues the consolidation work that mnemonic has still
// to plan, across every partition.
type ConsolidationPlanner interface {
	// PlanConsolidation writes the pass of every consolidation group that
	// holds work, and returns the groups it read, with the partition of each.
	// A group holds work where a fact of it waits for its first pass, and
	// where an observation of it lost a fact and needs its text written again.
	//
	// The queue holds one pass for each group. A group whose pass is already
	// queued takes no second one, and a group whose pass a claimant holds
	// keeps the pass that is running. Both come back with the rest, so a
	// caller that waits for these waits for every group that holds work.
	//
	// A record whose scope was removed is absent, and so is a record of a
	// scope that is not enabled: nothing can read either without the
	// instructions that produced it, so neither keeps a scope of a partition
	// looking busy.
	//
	// The job of a group is a [JobConsolidate] job that runs at once. Its
	// subject is the scope, so removing the scope removes the job, and its
	// payload is the JSON object {"tag": {"Key": key, "Value": value},
	// "class": class}.
	PlanConsolidation(ctx context.Context) ([]GroupRef, error)
}

// A ConsolidationWriter queues the passes of one partition.
type ConsolidationWriter interface {
	// QueueConsolidation writes the pass of every group of this partition that
	// holds work, and returns the groups it read. A scope of zero takes every
	// scope of the partition, and any other scope takes that one alone and
	// returns [ErrScopeDisabled] where it is not enabled.
	//
	// It reads the same groups as [ConsolidationPlanner.PlanConsolidation] and
	// writes the same job for each, under the rules that method states. A
	// caller that waits for the passes waits for the groups this returns.
	QueueConsolidation(ctx context.Context, scope ScopeID) ([]ConsolidationGroup, error)
}
