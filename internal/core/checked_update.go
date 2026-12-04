package core

// CheckedUpdate is a parameterized single-row mutation with optimistic guards.
type CheckedUpdate struct {
	SQL  string
	Args []any
}
