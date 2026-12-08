package github

import (
	"errors"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

var (
	userCommand               = []string{"gh", "api", "user", "--jq", ".login"}
	recentCommand             = []string{"gh", "api", "user/repos?sort=pushed&per_page=10", "--jq", ".[].full_name"}
	storefrontCommand         = []string{"gh", "api", "repos/acme/storefront", "--jq", ".full_name"}
	partnersCommand           = []string{"gh", "api", "repos/Partner/billing", "--jq", ".full_name"}
	reviewTeamCommand         = []string{"gh", "api", "orgs/acme/teams/" + reviewTeamName, "--jq", ".slug"}
	partnersReviewTeamCommand = []string{"gh", "api", "orgs/Partner/teams/" + reviewTeamName, "--jq", ".slug"}
	errorAccessDenied         = errors.New("HTTP 404: Not Found")
	signedInAs                = "someone"
	recentlyPushed            = []string{"acme/one", "acme/two"}
)

// answers makes a stubbed gh that replies to the commands it has a text for, and fails every
// other one, including those given nil.
func answers(t *testing.T, replies map[string]any) *stubbedGh {
	t.Helper()
	return stubShellWith(t, func(arguments []string) ([]byte, error) {
		reply := replies[strings.Join(arguments, " ")]
		if reply == nil {
			return nil, errorAccessDenied
		}
		return []byte(reply.(string)), nil
	})
}

func key(command []string) string { return strings.Join(command, " ") }

func runChecks(t *testing.T, github *provider) []plugin.Finding {
	t.Helper()
	checks := github.Checks()
	if len(checks) != 1 {
		t.Fatalf("checks = %d, expected one", len(checks))
	}
	return checks[0].Run()
}

func findingsOf(findings []plugin.Finding, severity plugin.Severity) []plugin.Finding {
	var matching []plugin.Finding
	for _, finding := range findings {
		if finding.Severity == severity {
			matching = append(matching, finding)
		}
	}
	return matching
}

func TestChecksPassWhenGhIsSignedInAndReadsTheRepositoriesAndTheTeam(t *testing.T) {
	stub := answers(t, map[string]any{
		key(userCommand): signedInAs + "\n", key(storefrontCommand): "acme/storefront\n",
		key(partnersCommand): "Partner/billing\n", key(reviewTeamCommand): reviewTeamName + "\n",
		key(partnersReviewTeamCommand): reviewTeamName + "\n",
	})
	github := &provider{repositories: []pullrequests.Repository{storefront, partners}, reviewTeam: reviewTeamName}

	findings := runChecks(t, github)

	if len(findings) != 4 || len(findingsOf(findings, plugin.Passed)) != 4 {
		t.Fatalf("findings = %+v, expected four that passed", findings)
	}
	if !strings.Contains(findings[0].Text, signedInAs) {
		t.Fatalf("finding = %q, expected it to name the login %q", findings[0].Text, signedInAs)
	}
	stub.assertCommandsInAnyOrder(t, userCommand, storefrontCommand, partnersCommand, reviewTeamCommand, partnersReviewTeamCommand)
}

func TestChecksReportAnUnreadableRepositoryAsAProblemThatListsRecentRepositories(t *testing.T) {
	answers(t, map[string]any{
		key(userCommand): signedInAs, key(storefrontCommand): nil, key(partnersCommand): "Partner/billing\n",
		key(recentCommand): strings.Join(recentlyPushed, "\n") + "\n",
	})
	github := &provider{repositories: []pullrequests.Repository{storefront, partners}}

	findings := runChecks(t, github)

	problems := findingsOf(findings, plugin.Problem)
	if len(problems) != 1 || !strings.Contains(problems[0].Text, storefront.FullName()) || strings.Contains(problems[0].Text, partners.FullName()) {
		t.Fatalf("problems = %+v, expected one that names only %s", problems, storefront.FullName())
	}
	if !strings.Contains(problems[0].Fix, strings.Join(recentlyPushed, ", ")) {
		t.Fatalf("fix = %q, expected the recent repositories", problems[0].Fix)
	}
}

func TestChecksReportOneProblemAndReadNoRepositoryWhenGhIsNotSignedIn(t *testing.T) {
	stub := answers(t, map[string]any{key(userCommand): nil})
	github := &provider{repositories: []pullrequests.Repository{storefront, partners}, reviewTeam: reviewTeamName}

	findings := runChecks(t, github)

	if len(findings) != 1 || findings[0].Severity != plugin.Problem || !strings.Contains(findings[0].Fix, "gh auth login") {
		t.Fatalf("findings = %+v, expected one problem that says to sign in", findings)
	}
	stub.assertCommands(t, userCommand)
}

func TestChecksReportAnUnreadableReviewTeamAsAWarning(t *testing.T) {
	answers(t, map[string]any{key(userCommand): signedInAs, key(storefrontCommand): "acme/storefront\n", key(reviewTeamCommand): nil})
	github := &provider{repositories: []pullrequests.Repository{storefront}, reviewTeam: reviewTeamName}

	findings := runChecks(t, github)

	warnings := findingsOf(findings, plugin.Warning)
	if len(warnings) != 1 || len(findingsOf(findings, plugin.Problem)) != 0 {
		t.Fatalf("findings = %+v, expected one warning", findings)
	}
	if !strings.Contains(warnings[0].Text, reviewTeamName) || !strings.Contains(warnings[0].Fix, "gh auth refresh -s read:org") {
		t.Fatalf("warning = %+v", warnings[0])
	}
}

func TestChecksWarnAboutAReviewTeamMissingFromASecondOwnerAndNameThatOwner(t *testing.T) {
	answers(t, map[string]any{
		key(userCommand): signedInAs, key(storefrontCommand): "acme/storefront\n", key(partnersCommand): "Partner/billing\n",
		key(reviewTeamCommand): reviewTeamName + "\n", key(partnersReviewTeamCommand): nil,
	})
	github := &provider{repositories: []pullrequests.Repository{storefront, partners}, reviewTeam: reviewTeamName}

	findings := runChecks(t, github)

	warnings := findingsOf(findings, plugin.Warning)
	if len(warnings) != 1 || !strings.Contains(warnings[0].Text, partners.Owner) || strings.Contains(warnings[0].Text, "in "+storefront.Owner) {
		t.Fatalf("warnings = %+v, expected one that names only %s", warnings, partners.Owner)
	}
}

func TestChecksReadTheReviewTeamOnceForOwnersThatDifferOnlyInCase(t *testing.T) {
	lowercase := pullrequests.Repository{Owner: strings.ToLower(partners.Owner), Name: "reports"}
	stub := answers(t, map[string]any{
		key(userCommand): signedInAs, key(partnersCommand): "Partner/billing\n",
		key([]string{"gh", "api", "repos/" + lowercase.FullName(), "--jq", ".full_name"}): lowercase.FullName() + "\n",
		key(partnersReviewTeamCommand): reviewTeamName + "\n",
	})
	github := &provider{repositories: []pullrequests.Repository{partners, lowercase}, reviewTeam: reviewTeamName}

	runChecks(t, github)

	teamReads := 0
	for _, command := range stub.commands {
		if strings.Contains(strings.Join(command, " "), "/teams/") {
			teamReads++
		}
	}
	if teamReads != 1 {
		t.Fatalf("the team was read %d times", teamReads)
	}
}
