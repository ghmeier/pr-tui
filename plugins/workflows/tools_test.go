package workflows

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin/plugintest"
)

// servedTools serves the tools of a host whose [workflows] table also has the extra lines.
func servedTools(t *testing.T, provider *fakeProvider, extraSettings string) *plugintest.ToolClient {
	t.Helper()
	host, err := hostFor(t, provider, fmt.Sprintf("%s\n[mcp]\naddress = %q\n", extraSettings, plugintest.FreeAddress(t)))
	if err != nil {
		t.Fatal(err)
	}
	return plugintest.ServeTools(t, host.ToolServerURL(), host.Model())
}

const deployAllowed = `agent_workflows = ["deploy.yaml"]`

func listedWorkflows(t *testing.T, client *plugintest.ToolClient) []workflowSummary {
	t.Helper()
	text, failed := client.Call(t, "list_workflows", nil)
	var summaries []workflowSummary
	if err := json.Unmarshal([]byte(text), &summaries); failed || err != nil {
		t.Fatalf("list_workflows = %q, failed = %v, err = %v", text, failed, err)
	}
	return summaries
}

func summaryNamed(t *testing.T, summaries []workflowSummary, repository Repository, file string) (workflowSummary, bool) {
	t.Helper()
	for _, summary := range summaries {
		if summary.Repository == repository.FullName() && summary.File == file {
			return summary, true
		}
	}
	return workflowSummary{}, false
}

func TestListWorkflowsReportsAManualWorkflowWithItsInputsAndWhetherAgentsMayStartIt(t *testing.T) {
	provider := newFakeProvider()
	deploy := provider.workflows[storefrontRepository][0]
	client := servedTools(t, provider, deployAllowed)

	summaries := listedWorkflows(t, client)

	deployed, found := summaryNamed(t, summaries, storefrontRepository, deploy.File)
	if !found || deployed.Name != deploy.Name || deployed.DefaultBranch != deploy.DefaultBranch || !deployed.AgentsMayStart {
		t.Fatalf("summary = %+v, found = %v, workflow = %+v", deployed, found, deploy)
	}
	environment := deployed.Inputs[0]
	if len(deployed.Inputs) != len(deploy.Inputs) || environment.Kind != "choice" || !slices.Equal(environment.Options, deploy.Inputs[0].Options) || environment.Default != deploy.Inputs[0].Default {
		t.Fatalf("inputs = %+v, expected the inputs of %+v", deployed.Inputs, deploy.Inputs)
	}
}

func TestListWorkflowsMarksAWorkflowOutsideAgentWorkflowsAsNotStartableByAgents(t *testing.T) {
	provider := newFakeProvider()
	release := provider.workflows[billingRepository][1]
	client := servedTools(t, provider, deployAllowed)

	summaries := listedWorkflows(t, client)

	listed, found := summaryNamed(t, summaries, billingRepository, release.File)
	if !found || listed.AgentsMayStart || listed.Inputs == nil {
		t.Fatalf("summary = %+v, found = %v, expected %s listed with an empty list of inputs and no permission for agents", listed, found, release.Name)
	}
}

func TestListWorkflowsLeavesOutAWorkflowThatCannotBeStartedByHand(t *testing.T) {
	provider := newFakeProvider()
	checks := provider.workflows[storefrontRepository][1]
	client := servedTools(t, provider, deployAllowed)

	summaries := listedWorkflows(t, client)

	if _, found := summaryNamed(t, summaries, storefrontRepository, checks.File); found {
		t.Fatalf("summaries = %+v include %s, which has no manual trigger", summaries, checks.Name)
	}
}

func TestStartWorkflowStartsAnAllowedWorkflowOnTheGivenBranchWithTheGivenInputs(t *testing.T) {
	provider := newFakeProvider()
	deploy := provider.workflows[storefrontRepository][0]
	client := servedTools(t, provider, deployAllowed)
	inputs := map[string]string{"command": "migrate", "environment": "production", "replicas": "3"}
	// The inputs that the caller leaves out get their defaults.
	expected := map[string]string{
		"command": "migrate", "environment": "production", "replicas": "3",
		deploy.Inputs[1].Name: deploy.Inputs[1].Default, deploy.Inputs[3].Name: deploy.Inputs[3].Default,
	}

	text, failed := client.Call(t, "start_workflow", map[string]any{
		"repository": storefrontRepository.FullName(), "workflow": deploy.Name, "branch": "release", "inputs": inputs,
	})

	started := provider.startedWorkflows()
	if failed || len(started) != 1 || started[0].workflow.File != deploy.File || started[0].branch != "release" || fmt.Sprint(started[0].inputs) != fmt.Sprint(expected) {
		t.Fatalf("result = %q, failed = %v, started = %+v", text, failed, started)
	}
}

func TestStartWorkflowRunsOnTheDefaultBranchWhenNoneIsGiven(t *testing.T) {
	provider := newFakeProvider()
	deploy := provider.workflows[storefrontRepository][0]
	client := servedTools(t, provider, deployAllowed)

	text, failed := client.Call(t, "start_workflow", map[string]any{
		"repository": storefrontRepository.FullName(), "workflow": deploy.File, "inputs": map[string]string{"command": "migrate"},
	})

	started := provider.startedWorkflows()
	if failed || len(started) != 1 || started[0].branch != deploy.DefaultBranch {
		t.Fatalf("result = %q, failed = %v, started = %+v", text, failed, started)
	}
}

func TestStartWorkflowPassesTheDefaultOfARequiredInputTheCallerLeavesOut(t *testing.T) {
	provider := newFakeProvider()
	deploy := provider.workflows[storefrontRepository][0]
	requiredWithDefault := slices.Clone(deploy.Inputs)
	size := &requiredWithDefault[1]
	size.Required = true
	provider.workflows[storefrontRepository][0].Inputs = requiredWithDefault
	client := servedTools(t, provider, deployAllowed)

	text, failed := client.Call(t, "start_workflow", map[string]any{
		"repository": storefrontRepository.FullName(), "workflow": deploy.Name, "inputs": map[string]string{"command": "migrate"},
	})

	started := provider.startedWorkflows()
	if failed || len(started) != 1 || started[0].inputs[size.Name] != size.Default {
		t.Fatalf("result = %q, failed = %v, started = %+v", text, failed, started)
	}
}

func TestStartWorkflowRefusesAWorkflowThatAgentWorkflowsDoesNotName(t *testing.T) {
	provider := newFakeProvider()
	release := provider.workflows[billingRepository][1]
	client := servedTools(t, provider, deployAllowed)

	text, failed := client.Call(t, "start_workflow", map[string]any{"repository": billingRepository.FullName(), "workflow": release.Name})

	if !failed || !strings.Contains(text, "agent_workflows") || !strings.HasSuffix(text, "nothing was started") || len(provider.startedWorkflows()) != 0 {
		t.Fatalf("result = %q, failed = %v, started = %+v", text, failed, provider.startedWorkflows())
	}
}

func TestStartWorkflowRefusesEverythingWhenAgentWorkflowsIsEmpty(t *testing.T) {
	provider := newFakeProvider()
	deploy := provider.workflows[storefrontRepository][0]
	client := servedTools(t, provider, "")

	text, failed := client.Call(t, "start_workflow", map[string]any{
		"repository": storefrontRepository.FullName(), "workflow": deploy.Name, "inputs": map[string]string{"command": "migrate"},
	})

	if !failed || !strings.Contains(text, "agent_workflows is empty") || len(provider.startedWorkflows()) != 0 {
		t.Fatalf("result = %q, failed = %v, started = %+v", text, failed, provider.startedWorkflows())
	}
}

func TestStartWorkflowRefusesInputsTheWorkflowDoesNotAccept(t *testing.T) {
	provider := newFakeProvider()
	deploy := provider.workflows[storefrontRepository][0]
	client := servedTools(t, provider, deployAllowed)
	cases := map[string]map[string]string{
		"a value outside the choice":   {"command": "migrate", "environment": "moon"},
		"a missing required input":     {"environment": "staging"},
		"an input the workflow lacks":  {"command": "migrate", "colour": "red"},
		"a boolean that is neither":    {"command": "migrate", "verbose": "yes"},
		"a number that does not parse": {"command": "migrate", "replicas": "many"},
	}
	for name, inputs := range cases {
		t.Run(name, func(t *testing.T) {
			text, failed := client.Call(t, "start_workflow", map[string]any{
				"repository": storefrontRepository.FullName(), "workflow": deploy.Name, "inputs": inputs,
			})

			if !failed || !strings.Contains(text, deploy.Name) || !strings.HasSuffix(text, "nothing was started") || len(provider.startedWorkflows()) != 0 {
				t.Fatalf("result = %q, failed = %v, started = %+v", text, failed, provider.startedWorkflows())
			}
		})
	}
}

func TestStartWorkflowRefusesARepositoryThatIsNotConfigured(t *testing.T) {
	provider := newFakeProvider()
	client := servedTools(t, provider, deployAllowed)

	text, failed := client.Call(t, "start_workflow", map[string]any{"repository": "acme/elsewhere", "workflow": "deploy.yaml"})

	if !failed || !strings.Contains(text, "acme/elsewhere") || len(provider.startedWorkflows()) != 0 {
		t.Fatalf("result = %q, failed = %v", text, failed)
	}
}

func TestToolListingMarksListWorkflowsReadOnlyAndStartWorkflowNot(t *testing.T) {
	client := servedTools(t, newFakeProvider(), deployAllowed)

	hints := map[string]bool{}
	for _, listed := range client.Tools(t) {
		hints[listed.Name] = listed.Annotations != nil && listed.Annotations.ReadOnlyHint
	}

	if readOnly, found := hints["list_workflows"]; !found || !readOnly {
		t.Fatalf("hints = %v", hints)
	}
	if readOnly, found := hints["start_workflow"]; !found || readOnly {
		t.Fatalf("hints = %v", hints)
	}
}
