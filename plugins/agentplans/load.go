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

type typeListing struct {
	Types []struct {
		Name     string   `json:"name"`
		Statuses []string `json:"statuses"`
	} `json:"types"`
}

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

type checkoutResult struct {
	rows []Row
	err  error
}

const recentDocsLifetime = 3 * time.Second

var currentTime = time.Now

type recentDocs struct {
	mutex    sync.Mutex
	docs     []Doc
	listedAt time.Time
	listed   bool
}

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

func (checkout checkout) forgetDocs() {
	if checkout.recent == nil {
		return
	}
	checkout.recent.mutex.Lock()
	defer checkout.recent.mutex.Unlock()
	checkout.recent.listed = false
}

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

type typesCache struct {
	mutex    sync.Mutex
	statuses map[string][]string
}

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

type commitAuthor struct {
	name, email, commit string
}

func (checkout checkout) authors() map[string]commitAuthor {
	output, err := shell.RunIn(filepath.Join(checkout.path, ".apl"), "git", "log", "--diff-filter=A", "--name-only", "--format=@%an%x00%ae%x00%H")
	if err != nil {
		return nil
	}
	return parseAuthors(string(output))
}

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
		if body, err := os.ReadFile(path); err == nil {
			doc.PullRequestNumbers = pullRequestNumbers(string(body))
		}
		rows[index] = Row{Repository: checkout.name, Checkout: checkout.path, Path: path, Doc: doc, Statuses: statuses[doc.Type]}
	}
	return rows, nil
}

var (
	hashReference = regexp.MustCompile(`(?:^|[^\w&/])#(\d+)\b`)
	pullAddress   = regexp.MustCompile(`/pull/(\d+)\b`)
)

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
