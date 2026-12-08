package workflows

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/ghmeier/pr-tui/internal/plugin"
)

func listWorkflowsTool(provider Provider, settings boardSettings) plugin.Tool {
	return plugin.Tool{
		Name:        "list_workflows",
		Description: "Lists the workflows that can be started by hand in the configured repositories, with their inputs and whether agents may start them.",
		ReadOnly:    true,
		Run: func(plugin.ToolCall) plugin.ToolResult {
			return plugin.ToolResult{Command: func() (any, error) {
				workflows, err := inEach(settings.repositories, provider.Workflows)
				if err != nil {
					return nil, err
				}
				summaries := []workflowSummary{}
				for _, workflow := range workflows {
					if workflow.startableByHand() {
						summaries = append(summaries, summarize(workflow, settings.agentsMayStart(workflow)))
					}
				}
				return summaries, nil
			}}
		},
	}
}

// workflowSummary is one workflow in the list an agent reads.
type workflowSummary struct {
	Repository     string         `json:"repository"`
	Name           string         `json:"name"`
	File           string         `json:"file"`
	DefaultBranch  string         `json:"default_branch"`
	AgentsMayStart bool           `json:"agents_may_start"`
	Inputs         []inputSummary `json:"inputs"`
}

type inputSummary struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Required    bool     `json:"required"`
	Default     string   `json:"default"`
	Kind        string   `json:"kind"`
	Options     []string `json:"options,omitempty"`
}

func (kind InputKind) String() string {
	switch kind {
	case InputKindChoice:
		return "choice"
	case InputKindBoolean:
		return "boolean"
	case InputKindNumber:
		return "number"
	case InputKindEnvironment:
		return "environment"
	}
	return "text"
}

func summarize(workflow Workflow, agentsMayStart bool) workflowSummary {
	summary := workflowSummary{
		Repository: workflow.Repository.FullName(), Name: workflow.Name, File: workflow.File,
		DefaultBranch: workflow.DefaultBranch, AgentsMayStart: agentsMayStart, Inputs: []inputSummary{},
	}
	for _, input := range workflow.Inputs {
		summary.Inputs = append(summary.Inputs, inputSummary{
			Name: input.Name, Description: input.Description, Required: input.Required, Default: input.Default,
			Kind: input.Kind.String(), Options: input.Options,
		})
	}
	return summary
}

type startWorkflowInput struct {
	Repository string            `json:"repository" jsonschema:"the repository as owner/name, one of the configured repositories"`
	Workflow   string            `json:"workflow" jsonschema:"the workflow's name or file base name, as list_workflows reports it"`
	Branch     string            `json:"branch,omitempty" jsonschema:"the branch to run on; the workflow's default branch when left out"`
	Inputs     map[string]string `json:"inputs,omitempty" jsonschema:"input name to value, as text; true or false for a boolean"`
}

func startWorkflowTool(provider Provider, settings boardSettings) plugin.Tool {
	return plugin.Tool{
		Name:        "start_workflow",
		Description: "Starts a manual run of a workflow the person allowed in [workflows] agent_workflows; the run shows on the workflow boards.",
		Input:       startWorkflowInput{},
		Run: func(call plugin.ToolCall) plugin.ToolResult {
			request := call.Arguments.(startWorkflowInput)
			repository, known := parseRepository(request.Repository)
			if !known || !slices.Contains(settings.repositories, repository) {
				return plugin.ToolError(fmt.Errorf("%q is not one of the configured repositories; list_workflows has them; nothing was started", request.Repository))
			}
			if len(settings.agentWorkflows) == 0 {
				return plugin.ToolError(fmt.Errorf("agents may not start %s in %s: [workflows] agent_workflows is empty; nothing was started", request.Workflow, request.Repository))
			}
			return plugin.ToolResult{
				Refresh: true,
				Command: func() (any, error) { return startAllowedWorkflow(provider, settings, repository, request) },
			}
		},
	}
}

// startAllowedWorkflow finds the workflow and checks the request against it, so that nothing is
// started unless every part of the request is valid. The workflow's own name and file are only
// known once it is found, which is why the allowed list is checked here and not earlier.
func startAllowedWorkflow(provider Provider, settings boardSettings, repository Repository, request startWorkflowInput) (any, error) {
	workflows, err := provider.Workflows(repository)
	if err != nil {
		return nil, err
	}
	index := slices.IndexFunc(workflows, func(workflow Workflow) bool {
		return workflow.Name == request.Workflow || workflow.File == request.Workflow
	})
	if index < 0 {
		return nil, fmt.Errorf("%s has no workflow %q; list_workflows has them; nothing was started", repository.FullName(), request.Workflow)
	}
	workflow := workflows[index]
	switch {
	case !settings.agentsMayStart(workflow):
		return nil, fmt.Errorf("agents may not start %s in %s: [workflows] agent_workflows does not include it; nothing was started", workflow.Name, repository.FullName())
	case !workflow.startableByHand():
		return nil, fmt.Errorf("%s in %s cannot be started by hand; nothing was started", workflow.Name, repository.FullName())
	}
	if err := checkInputs(workflow, request.Inputs); err != nil {
		return nil, err
	}
	branch := request.Branch
	if branch == "" {
		branch = workflow.DefaultBranch
	}
	if err := provider.StartWorkflow(workflow, branch, withDefaults(workflow, request.Inputs)); err != nil {
		return nil, err
	}
	return map[string]any{"repository": repository.FullName(), "workflow": workflow.Name, "branch": branch, "started": true}, nil
}

// withDefaults adds the default of each input the caller left out. The provider passes a
// required input even when it is empty, so without this a required input that has a default
// would be sent blank instead of getting that default.
func withDefaults(workflow Workflow, values map[string]string) map[string]string {
	filled := maps.Clone(values)
	if filled == nil {
		filled = map[string]string{}
	}
	for _, input := range workflow.Inputs {
		if _, given := filled[input.Name]; !given && input.Default != "" {
			filled[input.Name] = input.Default
		}
	}
	return filled
}

// checkInputs rejects values the workflow does not accept, with the same rules as the form for a
// manual run, plus the ones the form cannot get wrong because it offers only the valid choices.
func checkInputs(workflow Workflow, values map[string]string) error {
	refuse := func(format string, arguments ...any) error {
		return fmt.Errorf("%s in %s: %s; nothing was started", workflow.Name, workflow.Repository.FullName(), fmt.Sprintf(format, arguments...))
	}
	for name := range values {
		if !slices.ContainsFunc(workflow.Inputs, func(input WorkflowInput) bool { return input.Name == name }) {
			return refuse("it has no input %q", name)
		}
	}
	for _, input := range workflow.Inputs {
		value, given := values[input.Name]
		if !given {
			if input.Required && input.Default == "" {
				return refuse("input %q is required", input.Name)
			}
			continue
		}
		if problem := inputProblem(input.Kind, input.Required, value); problem != "" {
			return refuse("input %q is %s", input.Name, problem)
		}
		switch {
		case input.Kind == InputKindChoice && value != "" && !slices.Contains(input.Options, value):
			return refuse("input %q must be one of %v, not %q", input.Name, input.Options, value)
		case input.Kind == InputKindBoolean && value != "" && value != strconv.FormatBool(true) && value != strconv.FormatBool(false):
			return refuse("input %q must be true or false, not %q", input.Name, value)
		}
	}
	return nil
}
