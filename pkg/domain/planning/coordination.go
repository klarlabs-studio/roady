package planning

// CoordinationScope says how far claims reach: where execution state is
// shared, so where "one claim, one winner" holds (docs/coordination.md).
// Locks and claims are local-filesystem coordination; nothing here implies
// atomicity across clones or machines.
type CoordinationScope struct {
	// Shared is true when state lives in the common git directory, seen by
	// every worktree of the repository on this machine. False outside git
	// or with policy shared_state: false: state is this checkout's alone.
	Shared bool
	// Remotes is true when the repository has a remote, so other clones of
	// it (here or on other machines) may exist and do not see these claims.
	Remotes bool
}

// Note is the sentence a claim result and the brief carry about the scope,
// or "" when every checkout that could work on the project shares state.
func (c CoordinationScope) Note() string {
	switch {
	case !c.Shared:
		return "claims are kept in this checkout only: other checkouts, clones and machines do not see them, so they do not stop work on the same task elsewhere"
	case c.Remotes:
		return "claims are shared with this repository's worktrees on this machine only; other clones and machines do not see them"
	}
	return ""
}
