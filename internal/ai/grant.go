package ai

import (
	"context"
	"slices"
)

// Skills modes of a chat run. Manual, the default, puts the user's selected
// skills in the prompt and gives the model no skill reading tools. Auto lists
// the allowed skills and lets the model load them.
const (
	SkillModeManual = "manual"
	SkillModeAuto   = "auto"
)

// GrantOptions limits what one run's MCP grant exposes. It travels in the
// context passed to Grant. A grant without options is unrestricted.
type GrantOptions struct {
	SkillMode string
	// FilterSkills limits skill reading to AllowedSkills, which may be empty.
	FilterSkills  bool
	AllowedSkills []string
	// Delegation lists the sub-agent tools for the run. Only a chat turn of a
	// thread with sub-agents on sets it.
	Delegation bool
	// Depth is 0 for a chat run and 1 for a sub-agent, which cannot delegate.
	Depth int
	// ThreadID is the chat thread the run belongs to, and RunID the run itself.
	ThreadID string
	RunID    string
}

type grantOptionsKey struct{}

func WithGrantOptions(ctx context.Context, options GrantOptions) context.Context {
	return context.WithValue(ctx, grantOptionsKey{}, options)
}

func GrantOptionsFromContext(ctx context.Context) (GrantOptions, bool) {
	options, ok := ctx.Value(grantOptionsKey{}).(GrantOptions)
	return options, ok
}

// grantContext attaches the run's skills mode, thread and sub-agent rights to
// the context of its grant. A run with none of them is unrestricted.
func (r Request) grantContext(ctx context.Context) context.Context {
	if r.SkillMode == "" && !r.Delegation && r.Depth == 0 && r.ThreadID == "" {
		return ctx
	}
	return WithGrantOptions(ctx, GrantOptions{SkillMode: r.SkillMode,
		FilterSkills: r.SkillMode == SkillModeAuto, AllowedSkills: slices.Clone(r.AllowedSkills),
		Delegation: r.Delegation && r.Depth == 0, Depth: r.Depth, ThreadID: r.ThreadID, RunID: r.runID})
}
