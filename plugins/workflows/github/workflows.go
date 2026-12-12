package github

import (
	"encoding/json"
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/ghmeier/pr-tui/internal/shell"
	"github.com/ghmeier/pr-tui/plugins/workflows"
)

const workflowFilesQuery = `query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    defaultBranchRef { name }
    object(expression: "HEAD:.github/workflows") {
      ... on Tree { entries { name object { ... on Blob { text } } } }
    }
  }
}`

func (github *provider) Workflows(repository workflows.Repository) ([]workflows.Workflow, error) {
	github.mutex.Lock()
	cache, known := github.workflowsByRepository[repository]
	if !known {
		cache = &cachedWorkflows{}
		github.workflowsByRepository[repository] = cache
	}
	github.mutex.Unlock()

	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if !cache.listed || github.now().Sub(cache.listedAt) >= workflowsLifetime {
		listed, err := fetchWorkflows(repository)
		if err != nil {
			return nil, err
		}
		cache.workflows, cache.listedAt, cache.listed = listed, github.now(), true
	}
	return slices.Clone(cache.workflows), nil
}

func fetchWorkflows(repository workflows.Repository) ([]workflows.Workflow, error) {
	listing, err := shell.Run("gh", "api", fmt.Sprintf("repos/%s/actions/workflows?per_page=100", repository.FullName()))
	if err != nil {
		return nil, err
	}
	var listed struct {
		Workflows []struct {
			Name  string `json:"name"`
			Path  string `json:"path"`
			URL   string `json:"html_url"`
			State string `json:"state"`
		} `json:"workflows"`
	}
	if err := json.Unmarshal(listing, &listed); err != nil {
		return nil, err
	}
	if len(listed.Workflows) == 0 {
		return nil, nil
	}
	texts, defaultBranch, err := fetchWorkflowTexts(repository)
	if err != nil {
		return nil, err
	}
	var result []workflows.Workflow
	for _, entry := range listed.Workflows {
		if entry.State != "active" {
			continue
		}
		file := baseName(entry.Path)
		triggers, schedules := parseTriggers(texts[file])
		result = append(result, workflows.Workflow{
			Repository: repository, Name: entry.Name, File: file, URL: entry.URL, Triggers: triggers, Schedules: schedules,
			Inputs: parseInputs(texts[file]), DefaultBranch: defaultBranch,
		})
	}
	return result, nil
}

func fetchWorkflowTexts(repository workflows.Repository) (map[string]string, string, error) {
	output, err := shell.Run("gh", "api", "graphql",
		"-f", "query="+workflowFilesQuery, "-f", "owner="+repository.Owner, "-f", "name="+repository.Name)
	if err != nil {
		return nil, "", err
	}
	var response struct {
		Data struct {
			Repository struct {
				DefaultBranchRef struct {
					Name string `json:"name"`
				} `json:"defaultBranchRef"`
				Object struct {
					Entries []struct {
						Name   string `json:"name"`
						Object struct {
							Text string `json:"text"`
						} `json:"object"`
					} `json:"entries"`
				} `json:"object"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, "", err
	}
	texts := map[string]string{}
	for _, entry := range response.Data.Repository.Object.Entries {
		texts[entry.Name] = entry.Object.Text
	}
	return texts, response.Data.Repository.DefaultBranchRef.Name, nil
}

func parseTriggers(text string) (triggers []workflows.Trigger, schedules []string) {
	on := onNode(text)
	var events []string
	switch on.Kind {
	case yaml.ScalarNode:
		events = []string{on.Value}
	case yaml.SequenceNode:
		for _, event := range on.Content {
			events = append(events, event.Value)
		}
	case yaml.MappingNode:
		for index := 0; index+1 < len(on.Content); index += 2 {
			event, definition := on.Content[index].Value, on.Content[index+1]
			events = append(events, event)
			if event == "schedule" {
				schedules = cronExpressions(definition)
			}
		}
	}
	for _, event := range events {
		trigger := triggerOfEvent(event)
		if !slices.Contains(triggers, trigger) {
			triggers = append(triggers, trigger)
		}
	}
	return triggers, schedules
}

func onNode(text string) yaml.Node {
	var file struct {
		On yaml.Node `yaml:"on"`
	}
	if err := yaml.Unmarshal([]byte(text), &file); err != nil {
		return yaml.Node{}
	}
	return file.On
}

func cronExpressions(schedule *yaml.Node) []string {
	var expressions []string
	for _, entry := range schedule.Content {
		for index := 0; index+1 < len(entry.Content); index += 2 {
			if entry.Content[index].Value == "cron" {
				expressions = append(expressions, entry.Content[index+1].Value)
			}
		}
	}
	return expressions
}
