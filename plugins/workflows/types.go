package workflows

import (
	"slices"
	"time"

	"github.com/ghmeier/pr-tui/internal/ui"
)

type Repository struct {
	Owner string
	Name  string
}

func (repository Repository) FullName() string {
	return repository.Owner + "/" + repository.Name
}

type RunStatus int

const (
	RunStatusQueued RunStatus = iota
	RunStatusRunning
	RunStatusSucceeded
	RunStatusFailed
	RunStatusCancelled
	RunStatusSkipped
)

type QueueState int

const (
	QueueStateQueued QueueState = iota
	QueueStateAwaitingChecks
	QueueStateMergeable
	QueueStateUnmergeable
	QueueStateLocked
)

type QueueEntry struct {
	Repository           Repository
	Position             int
	State                QueueState
	Checks               RunStatus
	Number               int
	Title                string
	URL                  string
	Author               string
	EnqueuedAt           time.Time
	EstimatedTimeToMerge time.Duration
}

type Trigger int

const (
	TriggerOther Trigger = iota
	TriggerPush
	TriggerPullRequest
	TriggerSchedule
	TriggerManual
	TriggerMergeQueue
)

type Run struct {
	Repository   Repository
	ID           int64
	Attempt      int
	URL          string
	Workflow     string
	WorkflowFile string
	Title        string
	Branch       string
	Trigger      Trigger
	Status       RunStatus
	Actor        string
	CreatedAt    time.Time
	StartedAt    time.Time
	UpdatedAt    time.Time
}

type Workflow struct {
	Repository    Repository
	Name          string
	File          string
	URL           string
	Triggers      []Trigger
	Schedules     []string
	Inputs        []WorkflowInput
	DefaultBranch string
}

type InputKind int

const (
	InputKindText InputKind = iota
	InputKindChoice
	InputKindBoolean
	InputKindNumber
	InputKindEnvironment
)

type WorkflowInput struct {
	Name        string
	Description string
	Required    bool
	Default     string
	Kind        InputKind
	Options     []string
}

func (workflow Workflow) startableByHand() bool {
	return slices.Contains(workflow.Triggers, TriggerManual)
}

type Job struct {
	Name        string
	Status      RunStatus
	StartedAt   time.Time
	CompletedAt time.Time
	URL         string
	Steps       []Step
}

type Step struct {
	Name        string
	Status      RunStatus
	StartedAt   time.Time
	CompletedAt time.Time
}

type RunQuery struct {
	Repository   Repository
	Statuses     []RunStatus
	Triggers     []Trigger
	WorkflowFile string
	Limit        int
}

func (status RunStatus) finished() bool {
	return status != RunStatusQueued && status != RunStatusRunning
}

func (status RunStatus) name() string {
	switch status {
	case RunStatusQueued:
		return "queued"
	case RunStatusRunning:
		return "running"
	case RunStatusSucceeded:
		return "succeeded"
	case RunStatusFailed:
		return "failed"
	case RunStatusCancelled:
		return "cancelled"
	}
	return "skipped"
}

func (status RunStatus) mark() string {
	switch status {
	case RunStatusQueued:
		return "⏳"
	case RunStatusRunning:
		return "🟡"
	case RunStatusSucceeded:
		return "🟢"
	case RunStatusFailed:
		return "🔴"
	case RunStatusCancelled:
		return "⚪"
	}
	return "⏭️"
}

func (state QueueState) word() string {
	switch state {
	case QueueStateAwaitingChecks:
		return "awaiting checks"
	case QueueStateMergeable:
		return "mergeable"
	case QueueStateUnmergeable:
		return "unmergeable"
	case QueueStateLocked:
		return "locked"
	}
	return "queued"
}

func (trigger Trigger) word() string {
	switch trigger {
	case TriggerPush:
		return "push"
	case TriggerPullRequest:
		return "pull request"
	case TriggerSchedule:
		return "schedule"
	case TriggerManual:
		return "manual"
	case TriggerMergeQueue:
		return "merge queue"
	}
	return "other"
}

func (run Run) startedAt() time.Time {
	if run.StartedAt.IsZero() {
		return run.CreatedAt
	}
	return run.StartedAt
}

func (run Run) duration(now time.Time) time.Duration {
	return elapsed(run.StartedAt, run.UpdatedAt, run.Status.finished(), now)
}

func (job Job) duration(now time.Time) time.Duration {
	return elapsed(job.StartedAt, job.CompletedAt, job.CompletedAt.After(job.StartedAt), now)
}

func (step Step) duration(now time.Time) time.Duration {
	return elapsed(step.StartedAt, step.CompletedAt, step.CompletedAt.After(step.StartedAt), now)
}

func elapsed(start, end time.Time, ended bool, now time.Time) time.Duration {
	switch {
	case start.IsZero():
		return 0
	case ended:
		return max(end.Sub(start), 0)
	}
	return max(now.Sub(start), 0)
}

func ageText(since time.Time) string {
	if since.IsZero() {
		return ""
	}
	return ui.AgeText(since) + " ago"
}
