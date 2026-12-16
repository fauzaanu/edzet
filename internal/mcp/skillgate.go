package mcp

import (
	"context"
	"path"
	"slices"
	"strconv"
	"strings"

	"edzet/internal/ai"
	"edzet/internal/model"
	"edzet/internal/skills"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// manualHidden are the tools a run in Manual skills mode does not have: its
// selected skills are already in the prompt.
var manualHidden = []string{"edzet_list_skills", "edzet_read_skill", "edzet_read_skill_file", "edzet_toggle_skill"}

// forRun returns a view of a shared catalog limited by one run's options. The
// entries stay shared, so a view costs no tool or schema building.
func (cat *toolCatalog) forRun(options ai.GrantOptions) *toolCatalog {
	view := *cat
	view.run = &options
	if options.Depth > 0 {
		view.browserTarget = &browserRunTarget{}
	}
	return &view
}

// hidden reports whether the run's skills mode or its sub-agent rights remove
// a tool.
func (cat *toolCatalog) hidden(name string) bool {
	if cat.browserDenied(name) {
		return true
	}
	if cat.run != nil && cat.run.SkillMode == ai.SkillModeManual && slices.Contains(manualHidden, name) {
		return true
	}
	reason, _ := cat.delegationRefusal(name)
	return reason != ""
}

// hiddenTool refuses a call of a hidden tool and says why.
func (cat *toolCatalog) hiddenTool(name string) *sdk.CallToolResult {
	if cat.browserDenied(name) {
		return toolErrorResult("browser tool unavailable in disabled or read-only mode")
	}
	if reason, message := cat.delegationRefusal(name); reason != "" {
		return reasonResult(model.ErrValidation, reason, message)
	}
	return toolErrorResult(domainError(&model.Error{Code: model.ErrValidation,
		Message: "tool " + name + " is unavailable: skills are in Manual mode, so only the skills the user selected apply and their instructions are already in the prompt"}).Error())
}

// applyRunOptions refuses direct calls of hidden tools and hands the run's
// options to the skill tool handlers.
func applyRunOptions(server *sdk.Server, cat *toolCatalog) {
	server.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, request sdk.Request) (sdk.Result, error) {
			if call, ok := request.(*sdk.CallToolRequest); ok && method == "tools/call" && cat.hidden(call.Params.Name) {
				return cat.hiddenTool(call.Params.Name), nil
			}
			return next(ai.WithGrantOptions(ctx, *cat.run), method, request)
		}
	})
}

// runMayRead reports whether the calling run may see a skill's instructions: a
// turned-off skill is never readable, and an AI run is further limited to the
// skills allowed for its chat.
func runMayRead(ctx context.Context, skill skills.Skill) bool {
	if !skill.Enabled {
		return false
	}
	options, ok := ai.GrantOptionsFromContext(ctx)
	if !ok {
		return true
	}
	if options.SkillMode == ai.SkillModeManual {
		return false
	}
	return !options.FilterSkills || slices.Contains(options.AllowedSkills, skill.Name)
}

func readableSkill(ctx context.Context, sk *skills.Manager, name string) (skills.SkillDetail, error) {
	detail, err := sk.Get(name)
	if err != nil {
		return skills.SkillDetail{}, err
	}
	if !runMayRead(ctx, detail.Skill) {
		reason := "is not allowed for this chat"
		if !detail.Skill.Enabled {
			reason = "is turned off"
		}
		return skills.SkillDetail{}, &model.Error{Code: model.ErrValidation, Message: "skill " + strconv.Quote(name) + " " + reason}
	}
	return detail, nil
}

// runSkills limits the skill list of a filtered run to the skills it may read.
func runSkills(ctx context.Context, items []skills.Skill) []skills.Skill {
	if options, ok := ai.GrantOptionsFromContext(ctx); !ok || !options.FilterSkills {
		return items
	}
	return slices.DeleteFunc(slices.Clone(items), func(skill skills.Skill) bool { return !runMayRead(ctx, skill) })
}

// runMayReadPluginFile keeps an AI run from reading a skill it may not use out
// of the plugin that ships it.
func runMayReadPluginFile(ctx context.Context, sk *skills.Manager, file string) error {
	if _, restricted := ai.GrantOptionsFromContext(ctx); !restricted || sk == nil {
		return nil
	}
	parts := strings.Split(path.Clean(strings.ReplaceAll(file, `\`, "/")), "/")
	if len(parts) < 2 || !strings.EqualFold(parts[0], "skills") {
		return nil
	}
	_, err := readableSkill(ctx, sk, strings.ToLower(parts[1]))
	return err
}
