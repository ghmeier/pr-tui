package agentsessions

import "time"

type Status string

const (
	StatusIdle    Status = "idle"
	StatusBusy    Status = "busy"
	StatusBlocked Status = "blocked"
	StatusUnknown Status = "unknown"
)

type PullRequestReference struct {
	Repository string
	Number     int
}

type Session struct {
	ID           string
	Name         string
	Repository   string
	Branch       string
	Status       Status
	LastActive   time.Time
	PullRequests []PullRequestReference
	Documents    []string
}
