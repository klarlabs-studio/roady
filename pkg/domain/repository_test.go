package domain

// A pointer assignment distinguishes a type alias from a separate interface
// with the same methods.
var _ *Repository = (*WorkspaceRepository)(nil)
