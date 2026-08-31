package store

import (
	"context"
	"time"
)

// A Schedule is one kind of periodic work, and what the store holds about it:
// when it runs next, and what the last run did.
//
// A schedule belongs to no partition. The work it runs reads every partition
// the store holds, so a schedule sits beside the queue with the jobs that were
// abandoned and the partitions themselves.
//
// The row is the schedule and the claim on it is the lock, so one tick makes
// one run however many processes are running.
type Schedule struct {
	// Name is the kind of work, such as the planning of extraction. Mnemonic
	// chooses the names, and one name is one row.
	Name string

	// RunAfter is when this work runs next. A claim takes a schedule whose
	// time has come and that no claimant holds.
	RunAfter time.Time

	// Attempts counts the runs that failed since the last one that did not.
	// It returns to zero when a run succeeds.
	Attempts int

	// LastRunAt is when the last run finished, and LastError what it reported.
	// LastError is empty for a run that did not fail.
	LastRunAt time.Time
	LastError string
}

// A ScheduleReader reads the periodic work of a store.
type ScheduleReader interface {
	// Schedules returns every schedule the store holds, by name. An
	// application reads it to see when each kind of work last ran.
	Schedules(ctx context.Context) ([]Schedule, error)
}

// A ScheduleWriter declares the periodic work that a process runs.
type ScheduleWriter interface {
	// EnsureSchedule writes a schedule that is not there, to run at first. A
	// schedule that is there already stands with the time it holds, so every
	// process declares the work it runs and the first one to do it sets the
	// clock.
	EnsureSchedule(ctx context.Context, name string, first time.Time) error
}
