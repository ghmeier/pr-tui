package github

import (
	"testing"

	"github.com/ghmeier/pr-tui/plugins/workflows"
)

var deployWorkflow = workflows.Workflow{
	Repository: storefront, Name: "Deploy CI", File: "deploy.yaml",
	Inputs: []workflows.WorkflowInput{
		{Name: "environment", Required: true, Kind: workflows.InputKindChoice, Options: []string{"staging", "production"}},
		{Name: "size", Kind: workflows.InputKindChoice, Options: []string{"S", "M"}},
		{Name: "command", Kind: workflows.InputKindText},
	},
}

func TestStartWorkflowPassesTheBranchAndTheInputsInDeclaredOrder(t *testing.T) {
	stub := stubShell(t, "")

	err := newProvider(nil).StartWorkflow(deployWorkflow, "release", map[string]string{"command": "make all", "size": "M", "environment": "staging"})

	if err != nil {
		t.Fatal(err)
	}
	stub.assertCommands(t, []string{
		"gh", "workflow", "run", "deploy.yaml", "-R", "acme/storefront", "--ref", "release",
		"-f", "environment=staging", "-f", "size=M", "-f", "command=make all",
	})
}

func TestStartWorkflowSkipsEmptyInputsUnlessTheyAreRequired(t *testing.T) {
	stub := stubShell(t, "")

	newProvider(nil).StartWorkflow(deployWorkflow, "main", map[string]string{"size": "", "command": "ls"})

	stub.assertCommands(t, []string{
		"gh", "workflow", "run", "deploy.yaml", "-R", "acme/storefront", "--ref", "main",
		"-f", "environment=", "-f", "command=ls",
	})
}

func TestRerunRunsAllJobsOfTheRunByItsIDAndOnlyTheFailedOnesWhenAsked(t *testing.T) {
	stub := stubShell(t, "")
	run := workflows.Run{Repository: storefront, ID: 4417}

	allErr := newProvider(nil).Rerun(run, false)
	failedErr := newProvider(nil).Rerun(run, true)

	if allErr != nil || failedErr != nil {
		t.Fatal(allErr, failedErr)
	}
	stub.assertCommands(t,
		[]string{"gh", "run", "rerun", "4417", "-R", "acme/storefront"},
		[]string{"gh", "run", "rerun", "4417", "-R", "acme/storefront", "--failed"},
	)
}
