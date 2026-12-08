// Package adapter defines the contract between the factory and whatever
// proposes a change: a recorded fixture today, a coding agent or model later.
//
// An adapter is untrusted. It may edit files under the directory it is
// given and nothing else; the factory checks the result against policy
// afterwards and never takes the adapter's word for anything.
package adapter

import "context"

// KindFixture marks an adapter that replays recorded data instead of doing
// real work. Evidence produced with it is always classed as fixture evidence.
const KindFixture = "deterministic-fixture"

// Task is the work an adapter is asked to do.
type Task struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// Info identifies an adapter in evidence.
type Info struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Model string `json:"model"`
}

// Adapter proposes a change for a task by editing files under dir.
type Adapter interface {
	Info() Info
	Propose(ctx context.Context, task Task, dir string) error
}
