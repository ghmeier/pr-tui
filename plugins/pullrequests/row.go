package pullrequests

type Row struct {
	PullRequest     PullRequest
	Viewer          string
	TeamMembers     []string
	Checkout        string
	AgentsMayChange bool
}

func (row Row) Key() string {
	return row.PullRequest.URL
}
