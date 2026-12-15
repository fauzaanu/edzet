package model

import "context"

// MutationActor identifies who is performing a workspace mutation so automatic
// edit history snapshots carry rich provenance.
type MutationActor struct {
	Source         RevisionSource
	Kind           string // "human", "chat", "subagent", "inline", "external_mcp", "plugin"
	RunID          string
	ThreadID       string
	ParentThreadID string
	ParentRunID    string
	Harness        string
	Model          string
	Prompt         string
	ToolName       string
}

type mutationActorKey struct{}

// WithMutationActor attaches actor provenance to ctx.
func WithMutationActor(ctx context.Context, actor MutationActor) context.Context {
	return context.WithValue(ctx, mutationActorKey{}, actor)
}

// MutationActorFromContext extracts actor provenance from ctx.
func MutationActorFromContext(ctx context.Context) (MutationActor, bool) {
	if ctx == nil {
		return MutationActor{}, false
	}
	actor, ok := ctx.Value(mutationActorKey{}).(MutationActor)
	return actor, ok
}
