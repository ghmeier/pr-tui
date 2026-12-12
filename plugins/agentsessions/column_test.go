package agentsessions

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSessionColumnMarksThePullRequestThatASessionHasMentionedThePullRequest(t *testing.T) {
	fixture := newBoardFixture()
	session := fixture.mentioning("storefront-1", fixture.signIn)

	model := fixture.start(t, &fakeProvider{sessions: []Session{session}})

	if header := lineWith(model, "Review requested"); strings.Contains(header, columnHeader) {
		t.Fatalf("header = %q, expected no column of its own", header)
	}
	if line := lineWith(model, fixture.signIn.Title); !strings.Contains(line, sessionMark) {
		t.Fatalf("line = %q, expected the mark", line)
	}
	if line := lineWith(model, fixture.tidy.Title); strings.Contains(line, sessionMark) {
		t.Fatalf("line = %q, expected no mark for the other pull request", line)
	}
}

func TestSessionColumnMarksThePullRequestOnWhoseBranchASessionWorksInTheSameRepository(t *testing.T) {
	fixture := newBoardFixture()
	session := onBranch("storefront-2", fixture.source.Name, fixture.signIn.HeadBranch)

	model := fixture.start(t, &fakeProvider{sessions: []Session{session}})

	if line := lineWith(model, fixture.signIn.Title); !strings.Contains(line, sessionMark) {
		t.Fatalf("line = %q, expected the mark", line)
	}
}

func TestSessionColumnIgnoresASessionOnTheSameBranchInAnotherRepositoryAndASessionWithoutABranch(t *testing.T) {
	fixture := newBoardFixture()
	session := onBranch("warehouse-1", "warehouse", fixture.signIn.HeadBranch)
	scratch := Session{ID: "id-scratch", Name: "scratch-1"}
	fixture.tidy.HeadBranch = ""

	model := fixture.start(t, &fakeProvider{sessions: []Session{session, scratch}})

	for _, pullRequest := range []string{fixture.signIn.Title, fixture.tidy.Title} {
		if line := lineWith(model, pullRequest); line == "" || strings.Contains(line, sessionMark) {
			t.Fatalf("line = %q, expected the pull request without a session", line)
		}
	}
}

func TestSessionColumnShowsTheMarkOnceHoweverManySessionsMatch(t *testing.T) {
	fixture := newBoardFixture()
	older := fixture.mentioning("storefront-1", fixture.signIn)
	newer := fixture.mentioning("storefront-2", fixture.signIn)
	newer.LastActive = older.LastActive.Add(time.Hour)

	model := fixture.start(t, &fakeProvider{sessions: []Session{older, newer}})

	line := lineWith(model, fixture.signIn.Title)
	if strings.Count(line, sessionMark) != 1 || strings.Contains(line, older.Name) || strings.Contains(line, newer.Name) {
		t.Fatalf("line = %q, expected one mark and no session names", line)
	}
}

func TestSavedSessionColumnValuesAreRestoredToTheTypeTheColumnDraws(t *testing.T) {
	fixture := newBoardFixture()
	matched := map[string]any{fixture.signIn.URL: matchedSessions{fixture.mentioning("storefront-1", fixture.signIn)}}
	saved, err := json.Marshal(matched)
	if err != nil {
		t.Fatal(err)
	}

	restored, err := sessionColumn(&fakeProvider{}, "", nil).Restore(saved)

	if err != nil || !reflect.DeepEqual(restored, matched) {
		t.Fatalf("restored = %+v, err = %v, expected %+v", restored, err, matched)
	}
}
