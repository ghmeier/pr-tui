package pullrequeststest

import (
	"fmt"
	"testing"

	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

type Provider struct {
	pullrequests.Provider

	Source pullrequests.Repository
	Open   []pullrequests.PullRequest
}

func (provider *Provider) Repositories() []pullrequests.Repository {
	return []pullrequests.Repository{provider.Source}
}

func (provider *Provider) ReviewTeam() string { return "" }

func (provider *Provider) TeamMembers(pullrequests.Repository) ([]string, error) { return nil, nil }

func (provider *Provider) PullRequests() ([]pullrequests.PullRequest, string, error) {
	return provider.Open, "viewer", nil
}

func (provider *Provider) PullRequest(pullRequest pullrequests.PullRequest) (pullrequests.PullRequest, bool, error) {
	for _, open := range provider.Open {
		if open.URL == pullRequest.URL {
			return open, true, nil
		}
	}
	return pullRequest, false, nil
}

func (provider *Provider) LineCounts(pullrequests.Repository) (map[string]pullrequests.LineCount, error) {
	return nil, nil
}

func (provider *Provider) CIStates(pullrequests.Repository) (map[string]pullrequests.CIState, error) {
	return nil, nil
}

func (provider *Provider) Timeline(pullrequests.Repository) ([]pullrequests.TimelineItem, error) {
	return nil, nil
}

func Register(t testing.TB, provider pullrequests.Provider) string {
	t.Helper()
	name := fmt.Sprintf("fake-%p", provider)
	pullrequests.RegisterProvider(name, func(pullrequests.SectionDecoder) (pullrequests.Provider, error) {
		return provider, nil
	})
	return name
}
