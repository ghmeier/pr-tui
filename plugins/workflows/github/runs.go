package github

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/workflows"
)

// apiRun is the part of GitHub's workflow run that the board uses.
type apiRun struct {
	ID           int64     `json:"id"`
	Attempt      int       `json:"run_attempt"`
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	DisplayTitle string    `json:"display_title"`
	HeadBranch   string    `json:"head_branch"`
	Event        string    `json:"event"`
	Status       string    `json:"status"`
	Conclusion   string    `json:"conclusion"`
	CreatedAt    time.Time `json:"created_at"`
	RunStartedAt time.Time `json:"run_started_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	URL          string    `json:"html_url"`
	Actor        struct {
		Login string `json:"login"`
	} `json:"actor"`
}

func (run apiRun) neutral(repository workflows.Repository) workflows.Run {
	return workflows.Run{
		Repository: repository, ID: run.ID, Attempt: run.Attempt, URL: run.URL, Workflow: run.Name, WorkflowFile: baseName(run.Path),
		Title: run.DisplayTitle, Branch: run.HeadBranch, Trigger: triggerOfEvent(run.Event),
		Status: statusOf(run.Status, run.Conclusion), Actor: run.Actor.Login,
		CreatedAt: run.CreatedAt, StartedAt: run.RunStartedAt, UpdatedAt: run.UpdatedAt,
	}
}

func parseRuns(repository workflows.Repository, output []byte) ([]workflows.Run, error) {
	var response struct {
		WorkflowRuns []apiRun `json:"workflow_runs"`
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, err
	}
	runs := make([]workflows.Run, len(response.WorkflowRuns))
	for index, run := range response.WorkflowRuns {
		runs[index] = run.neutral(repository)
	}
	return runs, nil
}

func statusOf(status, conclusion string) workflows.RunStatus {
	switch status {
	case "in_progress":
		return workflows.RunStatusRunning
	case "completed":
		switch conclusion {
		case "success":
			return workflows.RunStatusSucceeded
		case "cancelled":
			return workflows.RunStatusCancelled
		case "skipped", "neutral":
			return workflows.RunStatusSkipped
		}
		return workflows.RunStatusFailed
	}
	return workflows.RunStatusQueued
}

func triggerOfEvent(event string) workflows.Trigger {
	switch event {
	case "push":
		return workflows.TriggerPush
	case "pull_request", "pull_request_target":
		return workflows.TriggerPullRequest
	case "schedule":
		return workflows.TriggerSchedule
	case "workflow_dispatch":
		return workflows.TriggerManual
	case "merge_group":
		return workflows.TriggerMergeQueue
	}
	return workflows.TriggerOther
}

// statusParameterOf is the value of the status parameter that selects exactly the runs of one status,
// or "" when no single value does. Some statuses are several of GitHub's, which the
// parameter cannot ask for together.
func statusParameterOf(status workflows.RunStatus) string {
	switch status {
	case workflows.RunStatusRunning:
		return "in_progress"
	case workflows.RunStatusSucceeded:
		return "success"
	case workflows.RunStatusCancelled:
		return "cancelled"
	}
	return ""
}

// eventParameterOf is the value of the event parameter that selects exactly the runs of one
// trigger, or "" when no single value does.
func eventParameterOf(trigger workflows.Trigger) string {
	switch trigger {
	case workflows.TriggerPush:
		return "push"
	case workflows.TriggerSchedule:
		return "schedule"
	case workflows.TriggerManual:
		return "workflow_dispatch"
	case workflows.TriggerMergeQueue:
		return "merge_group"
	}
	return ""
}

// Runs lists the runs of one workflow when the query names its file, and of the whole
// repository otherwise. It asks GitHub to narrow the runs by status or by event only when one
// value does it exactly, and narrows by the rest here. A query that GitHub does not narrow is
// answered from the repository's shared listing, so that the board, the feed, and the columns
// together ask for it once.
func (github *provider) Runs(query workflows.RunQuery) ([]workflows.Run, error) {
	statusParameter, eventParameter := "", ""
	if len(query.Statuses) == 1 {
		statusParameter = statusParameterOf(query.Statuses[0])
	}
	if len(query.Triggers) == 1 {
		eventParameter = eventParameterOf(query.Triggers[0])
	}
	var runs []workflows.Run
	var err error
	if query.WorkflowFile == "" && statusParameter == "" && eventParameter == "" {
		runs, err = github.recentRuns(query.Repository)
	} else {
		runs, err = github.narrowedRuns(query, statusParameter, eventParameter)
	}
	if err != nil {
		return nil, err
	}
	runs = slices.DeleteFunc(runs, func(run workflows.Run) bool {
		return (len(query.Statuses) > 0 && !slices.Contains(query.Statuses, run.Status)) ||
			(len(query.Triggers) > 0 && !slices.Contains(query.Triggers, run.Trigger))
	})
	if query.Limit > 0 && len(runs) > query.Limit {
		runs = runs[:query.Limit]
	}
	return runs, nil
}

// narrowedRuns asks GitHub for the runs that the query narrows by workflow, status, or event.
func (github *provider) narrowedRuns(query workflows.RunQuery, statusParameter, eventParameter string) ([]workflows.Run, error) {
	endpoint := fmt.Sprintf("repos/%s/actions/runs?per_page=%d", query.Repository.FullName(), query.Limit)
	if query.WorkflowFile != "" {
		endpoint = fmt.Sprintf("repos/%s/actions/workflows/%s/runs?per_page=%d", query.Repository.FullName(), query.WorkflowFile, query.Limit)
	}
	if statusParameter != "" {
		endpoint += "&status=" + statusParameter
	}
	if eventParameter != "" {
		endpoint += "&event=" + eventParameter
	}
	output, err := github.listingBody(endpoint)
	if err != nil {
		return nil, err
	}
	return parseRuns(query.Repository, output)
}

// recentRunsPageSize is how many of a repository's newest runs the shared listing holds. The
// listing is large, and fewer runs than GitHub's largest page still cover the latest run of nearly
// every workflow; the rest are looked up on their own.
const recentRunsPageSize = 50

// recentRunsLifetime is how long the shared listing is reused. It is short because runs change
// quickly, and only has to cover the callers of one refresh.
const recentRunsLifetime = 5 * time.Second

// repositoryRuns is a repository's shared listing of recent runs. Its mutex is held while the
// listing is fetched, so that callers that arrive meanwhile wait for it instead of asking again.
type repositoryRuns struct {
	mutex    sync.Mutex
	runs     []workflows.Run
	listedAt time.Time
	listed   bool
}

// recentRuns is the repository's newest runs, unfiltered. Each caller gets its own copy, because
// callers filter what they get in place.
func (github *provider) recentRuns(repository workflows.Repository) ([]workflows.Run, error) {
	github.mutex.Lock()
	listing, known := github.runListings[repository]
	if !known {
		listing = &repositoryRuns{}
		github.runListings[repository] = listing
	}
	github.mutex.Unlock()

	listing.mutex.Lock()
	defer listing.mutex.Unlock()
	if !listing.listed || github.now().Sub(listing.listedAt) >= recentRunsLifetime {
		output, err := github.listingBody(fmt.Sprintf("repos/%s/actions/runs?per_page=%d", repository.FullName(), recentRunsPageSize))
		if err != nil {
			return nil, err
		}
		runs, err := parseRuns(repository, output)
		if err != nil {
			return nil, err
		}
		listing.runs, listing.listedAt, listing.listed = runs, github.now(), true
	}
	return slices.Clone(listing.runs), nil
}

// LatestRuns reads the repository's recent runs and keeps the first run seen for each workflow
// file, because GitHub lists the newest first.
func (github *provider) LatestRuns(repository workflows.Repository) (map[string]workflows.Run, error) {
	runs, err := github.recentRuns(repository)
	if err != nil {
		return nil, err
	}
	latest := map[string]workflows.Run{}
	for _, run := range runs {
		if _, seen := latest[run.WorkflowFile]; !seen {
			latest[run.WorkflowFile] = run
		}
	}
	return latest, nil
}

func (github *provider) LatestRun(workflow workflows.Workflow) (workflows.Run, bool, error) {
	endpoint := fmt.Sprintf("repos/%s/actions/workflows/%s/runs?per_page=1", workflow.Repository.FullName(), workflow.File)
	output, err := shell.Run("gh", "api", endpoint)
	if err != nil {
		return workflows.Run{}, false, err
	}
	runs, err := parseRuns(workflow.Repository, output)
	if err != nil || len(runs) == 0 {
		return workflows.Run{}, false, err
	}
	return runs[0], true, nil
}

func (github *provider) Run(run workflows.Run) (workflows.Run, error) {
	output, err := shell.Run("gh", "api", fmt.Sprintf("repos/%s/actions/runs/%d", run.Repository.FullName(), run.ID))
	if err != nil {
		return workflows.Run{}, err
	}
	var current apiRun
	if err := json.Unmarshal(output, &current); err != nil {
		return workflows.Run{}, err
	}
	return current.neutral(run.Repository), nil
}

func (github *provider) Jobs(run workflows.Run) ([]workflows.Job, error) {
	endpoint := fmt.Sprintf("repos/%s/actions/runs/%d/jobs?per_page=100", run.Repository.FullName(), run.ID)
	output, err := shell.Run("gh", "api", endpoint)
	if err != nil {
		return nil, err
	}
	var response struct {
		Jobs []struct {
			Name        string    `json:"name"`
			Status      string    `json:"status"`
			Conclusion  string    `json:"conclusion"`
			StartedAt   time.Time `json:"started_at"`
			CompletedAt time.Time `json:"completed_at"`
			URL         string    `json:"html_url"`
			Steps       []struct {
				Name        string    `json:"name"`
				Status      string    `json:"status"`
				Conclusion  string    `json:"conclusion"`
				StartedAt   time.Time `json:"started_at"`
				CompletedAt time.Time `json:"completed_at"`
			} `json:"steps"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, err
	}
	jobs := make([]workflows.Job, len(response.Jobs))
	for index, job := range response.Jobs {
		jobs[index] = workflows.Job{
			Name: job.Name, Status: statusOf(job.Status, job.Conclusion), StartedAt: job.StartedAt, CompletedAt: job.CompletedAt, URL: job.URL,
		}
		for _, step := range job.Steps {
			jobs[index].Steps = append(jobs[index].Steps, workflows.Step{
				Name: step.Name, Status: statusOf(step.Status, step.Conclusion), StartedAt: step.StartedAt, CompletedAt: step.CompletedAt,
			})
		}
	}
	return jobs, nil
}
