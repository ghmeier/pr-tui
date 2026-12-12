package agentplans

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/internal/shell"
)

// listing is what "apl ls --json" prints.
type listing struct {
	Files []struct {
		File string `json:"file"`
		Type string `json:"type"`
		Meta struct {
			Title   string   `json:"title"`
			Status  string   `json:"status"`
			Tags    []string `json:"tags"`
			Created string   `json:"created"`
			Updated string   `json:"updated"`
		} `json:"meta"`
		Links []struct {
			Branch string `json:"branch"`
		} `json:"links"`
	} `json:"files"`
}

// typeListing is what "apl types --json" prints.
type typeListing struct {
	Types []struct {
		Name     string   `json:"name"`
		Statuses []string `json:"statuses"`
	} `json:"types"`
}

// load runs on a background goroutine. apl acts on its working directory, so it is started in
// each checkout. The checkouts load at the same time, because each one starts several programs.
// A checkout that fails does not hide the others: the rows of the checkouts that loaded are
// returned together with an error that names each checkout that did not.
func (settings settings) load() ([]plugin.Row, error) {
	results := make([]checkoutResult, len(settings.checkouts))
	var group sync.WaitGroup
	for index, checkout := range settings.checkouts {
		group.Add(1)
		go func() {
			defer group.Done()
			results[index].rows, results[index].err = checkout.rows(settings.logins)
		}()
	}
	group.Wait()

	var rows []Row
	var failures []error
	for index, result := range results {
		if errors.Is(result.err, exec.ErrNotFound) {
			return nil, errors.New("apl is not installed, so there are no plans to list")
		}
		if result.err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", settings.checkouts[index].name, result.err))
			continue
		}
		rows = append(rows, result.rows...)
	}
	if len(failures) == len(results) {
		return nil, errors.Join(failures...)
	}
	slices.SortFunc(rows, func(left, right Row) int {
		return cmp.Or(
			cmp.Compare(right.Doc.Updated, left.Doc.Updated),
			cmp.Compare(left.Repository, right.Repository),
			cmp.Compare(left.Doc.File, right.Doc.File),
		)
	})
	loaded := make([]plugin.Row, len(rows))
	for index, row := range rows {
		loaded[index] = row
	}
	return loaded, errors.Join(failures...)
}

// checkoutResult is what loading one checkout produced.
type checkoutResult struct {
	rows []Row
	err  error
}

// recentDocsLifetime is how long a listing is shared between the plans board and the Plan column of
// the pull request board, which both read it when the boards refresh together.
const recentDocsLifetime = 3 * time.Second

// currentTime is the clock that a listing's age is measured by. Tests replace it.
var currentTime = time.Now

// recentDocs is a checkout's last listing. Its mutex is held while apl runs, so that a caller that
// arrives meanwhile waits for the listing instead of running apl again.
type recentDocs struct {
	mutex    sync.Mutex
	docs     []Doc
	listedAt time.Time
	listed   bool
}

// docs is the checkout's documents, from a listing that was read a moment ago when there is one.
// Each caller gets its own copy.
func (checkout checkout) docs() ([]Doc, error) {
	recent := checkout.recent
	if recent == nil {
		return checkout.listDocs()
	}
	recent.mutex.Lock()
	defer recent.mutex.Unlock()
	if !recent.listed || currentTime().Sub(recent.listedAt) >= recentDocsLifetime {
		docs, err := checkout.listDocs()
		if err != nil {
			return nil, err
		}
		recent.docs, recent.listedAt, recent.listed = docs, currentTime(), true
	}
	return slices.Clone(recent.docs), nil
}

// forgetDocs drops the shared listing, for a change made through this program that the next
// refresh has to show.
func (checkout checkout) forgetDocs() {
	if checkout.recent == nil {
		return
	}
	checkout.recent.mutex.Lock()
	defer checkout.recent.mutex.Unlock()
	checkout.recent.listed = false
}

// listDocs runs apl in the checkout and reads its listing, without opening any document.
func (checkout checkout) listDocs() ([]Doc, error) {
	output, err := shell.RunIn(checkout.path, "apl", "ls", "--json")
	if err != nil {
		return nil, err
	}
	var parsed listing
	if err := json.Unmarshal(output, &parsed); err != nil {
		return nil, fmt.Errorf("cannot read the output of apl ls: %w", err)
	}
	docs := make([]Doc, len(parsed.Files))
	for index, file := range parsed.Files {
		docs[index] = Doc{
			File: file.File, Type: file.Type, Title: file.Meta.Title, Status: file.Meta.Status,
			Tags: file.Meta.Tags, Created: file.Meta.Created, Updated: file.Meta.Updated,
		}
		for _, link := range file.Links {
			docs[index].Branches = append(docs[index].Branches, link.Branch)
		}
	}
	return docs, nil
}

// typesCache holds the statuses each type of a checkout allows. They only change when apl's
// configuration does, so they are read once for the life of the program.
type typesCache struct {
	mutex    sync.Mutex
	statuses map[string][]string
}

// cachedStatusesByType returns the statuses of the checkout's types. A checkout whose types cannot
// be read has none, because its documents are still worth listing, and is asked again next time.
func (checkout checkout) cachedStatusesByType() map[string][]string {
	cache := checkout.types
	if cache == nil {
		statuses, _ := checkout.statusesByType()
		return statuses
	}
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if cache.statuses == nil {
		cache.statuses, _ = checkout.statusesByType()
	}
	return cache.statuses
}

// statusesByType runs apl in the checkout and reads the statuses each type of document allows.
func (checkout checkout) statusesByType() (map[string][]string, error) {
	output, err := shell.RunIn(checkout.path, "apl", "types", "--json")
	if err != nil {
		return nil, err
	}
	var parsed typeListing
	if err := json.Unmarshal(output, &parsed); err != nil {
		return nil, fmt.Errorf("cannot read the output of apl types: %w", err)
	}
	statuses := make(map[string][]string, len(parsed.Types))
	for _, listed := range parsed.Types {
		statuses[listed.Name] = listed.Statuses
	}
	return statuses, nil
}

// commitAuthor is whoever made the commit that first added a document to the docs branch.
type commitAuthor struct {
	name, email, commit string
}

// authors maps each document's file to whoever first added it to the docs branch. The names are
// a nicety, so a checkout that git cannot read just has none.
func (checkout checkout) authors() map[string]commitAuthor {
	output, err := shell.RunIn(filepath.Join(checkout.path, ".apl"), "git", "log", "--diff-filter=A", "--name-only", "--format=@%an%x00%ae%x00%H")
	if err != nil {
		return nil
	}
	return parseAuthors(string(output))
}

// parseAuthors reads git log output in which a line starting with "@" holds the author's name and
// email and the commit, separated by NUL characters, and the lines after it are the files that
// commit added. Commits come newest first, so the last commit to add a file, which is the oldest,
// decides its author.
func parseAuthors(log string) map[string]commitAuthor {
	authors := map[string]commitAuthor{}
	var current commitAuthor
	for _, line := range strings.Split(log, "\n") {
		switch {
		case strings.HasPrefix(line, "@"):
			fields := strings.SplitN(line[1:], "\x00", 3)
			current = commitAuthor{name: fields[0]}
			if len(fields) == 3 {
				current.email, current.commit = fields[1], fields[2]
			}
		case line != "":
			authors[line] = current
		}
	}
	return authors
}

// commitsByEmail picks one commit for each author of the documents, by which a provider can look
// the author up.
func commitsByEmail(docs []Doc, authors map[string]commitAuthor) map[string]string {
	commits := map[string]string{}
	for _, doc := range docs {
		author := authors[doc.File]
		if _, seen := commits[author.email]; author.email != "" && !seen {
			commits[author.email] = author.commit
		}
	}
	return commits
}

func (checkout checkout) rows(resolver *loginResolver) ([]Row, error) {
	docs, err := checkout.docs()
	if err != nil {
		return nil, err
	}
	statuses := checkout.cachedStatusesByType()
	authors := checkout.authors()
	logins := resolver.logins(filepath.Join(checkout.path, ".apl"), commitsByEmail(docs, authors))
	rows := make([]Row, len(docs))
	for index, doc := range docs {
		author := authors[doc.File]
		doc.Author = cmp.Or(logins[author.email], author.name)
		path := filepath.Join(checkout.path, ".apl", doc.File)
		// A document that cannot be read still has a row, only without pull requests.
		if body, err := os.ReadFile(path); err == nil {
			doc.PullRequestNumbers = pullRequestNumbers(string(body))
		}
		rows[index] = Row{Repository: checkout.name, Checkout: checkout.path, Path: path, Doc: doc, Statuses: statuses[doc.Type]}
	}
	return rows, nil
}

var (
	// A "#" starts a pull request number unless it belongs to a word, an HTML entity such as
	// &#123;, or a path.
	hashReference = regexp.MustCompile(`(?:^|[^\w&/])#(\d+)\b`)
	pullAddress   = regexp.MustCompile(`/pull/(\d+)\b`)
)

// pullRequestNumbers finds the pull requests a text mentions, each once, largest first.
func pullRequestNumbers(text string) []int {
	var numbers []int
	for _, expression := range []*regexp.Regexp{hashReference, pullAddress} {
		for _, match := range expression.FindAllStringSubmatch(text, -1) {
			number, err := strconv.Atoi(match[1])
			if err == nil && !slices.Contains(numbers, number) {
				numbers = append(numbers, number)
			}
		}
	}
	slices.SortFunc(numbers, func(left, right int) int { return right - left })
	return numbers
}
