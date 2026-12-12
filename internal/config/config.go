// Package config reads the configuration file. It owns the top-level keys and the
// [editor] table; every other table is a section that some other package decodes for itself.
package config

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const (
	defaultRefreshInterval = 3 * time.Minute
	defaultEditorName      = "VS Code"
)

var (
	defaultEditorCommand = []string{"code"}
	defaultPlugins       = []string{"pull_requests"}
)

type Editor struct {
	Name string
	// Command is the executable followed by its arguments.
	Command []string
	// TextCommand runs beside prs to write comments, reviews, and descriptions. It is empty when
	// they are written in $VISUAL or $EDITOR, which takes over the terminal.
	TextCommand []string
}

// MCP is where prs serves its tools to agents on this machine.
type MCP struct {
	// Address is a loopback host and a port, or empty when the tools are not served.
	Address string
}

// loopbackHosts are the only hosts the tools may be served on, because they are served to this
// machine only.
var loopbackHosts = []string{"127.0.0.1", "::1", "localhost"}

// IsLoopbackHost says whether the host name is one the tools may be served on.
func IsLoopbackHost(host string) bool {
	return slices.Contains(loopbackHosts, strings.ToLower(host))
}

// File is the validated form of the configuration file, with defaults applied.
type File struct {
	Plugins         []string
	RefreshInterval time.Duration
	Editor          Editor
	MCP             MCP
	// Directory is where the file is, which a setting that names another file resolves a
	// relative path against.
	Directory string

	sections map[string]map[string]any
}

// rawFile mirrors the keys this package owns as written, before validation.
type rawFile struct {
	Plugins         []string `toml:"plugins"`
	RefreshInterval string   `toml:"refresh_interval"`
	Editor          struct {
		Name string `toml:"name"`
		// Command is a string or a list of strings, so it is checked by editorCommandFrom.
		Command any `toml:"command"`
		// TextCommand has the same two forms as Command.
		TextCommand any `toml:"text_command"`
	} `toml:"editor"`
	MCP struct {
		Address string `toml:"address"`
	} `toml:"mcp"`
}

// ResolvePath picks the configuration file: the --config flag, then $PRS_CONFIG, then the
// XDG configuration directory, then ~/.config.
func ResolvePath(flagValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	if fromEnvironment := os.Getenv("PRS_CONFIG"); fromEnvironment != "" {
		return fromEnvironment, nil
	}
	if directory := os.Getenv("XDG_CONFIG_HOME"); directory != "" {
		return filepath.Join(directory, "prs", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "prs", "config.toml"), nil
}

// StateDirectory is the directory where prs keeps what it remembers between runs: the events
// database, the state of the feeds, and the rows the boards showed last time. It is prs inside $XDG_STATE_HOME, or inside
// ~/.local/state when that is not set. It is not created.
func StateDirectory() (string, error) {
	stateHome := os.Getenv("XDG_STATE_HOME")
	if stateHome == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		stateHome = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(stateHome, "prs"), nil
}

// ExpandHome replaces a leading ~ with the home directory, since the shell does not do it
// for paths read from a file.
func ExpandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, path[1:]), nil
}

// ResolveInDirectory expands a leading ~ and makes a relative path relative to the directory, which
// is the directory of the configuration file for a path read from it. A relative path is not
// relative to the working directory, because prs is started from anywhere.
func ResolveInDirectory(path, directory string) (string, error) {
	expanded, err := ExpandHome(path)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(expanded) {
		expanded = filepath.Join(directory, expanded)
	}
	return expanded, nil
}

// Load reads and validates the file. Every error names the file, and the offending key
// where there is one.
func Load(path string) (*File, error) {
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no configuration file at %s; run prs --setup to create one and check the machine, or prs --init to only create one", path)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var raw rawFile
	metadata, err := toml.Decode(string(text), &raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var everything map[string]any
	if _, err := toml.Decode(string(text), &everything); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	// Every table except [editor] and [mcp] belongs to some other package.
	sections := map[string]map[string]any{}
	for name, value := range everything {
		if table, isTable := value.(map[string]any); isTable && name != "editor" && name != "mcp" {
			sections[name] = table
		}
	}
	// Unknown keys are reported first, because a misspelt key would otherwise show up as a
	// confusing "missing" error for the key that was meant.
	for _, unknownKey := range metadata.Undecoded() {
		if _, isSection := sections[unknownKey[0]]; isSection {
			continue
		}
		// The contents of a malformed command are reported by validation, which names the key.
		if slices.Equal(unknownKey[:min(len(unknownKey), 2)], []string{"editor", "command"}) {
			continue
		}
		return nil, fmt.Errorf("%s: unknown key %q; check its spelling", path, unknownKey.String())
	}
	file, err := validate(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	file.sections = sections
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	file.Directory = filepath.Dir(path)
	return file, nil
}

// RejectUnknownSections fails on any table that is neither [editor], [mcp], nor one of the known
// sections, which are the tables that the caller's packages read. The error does not name
// the file; the caller does, once, for every error it reports.
func (file *File) RejectUnknownSections(known ...string) error {
	for _, name := range slices.Sorted(maps.Keys(file.sections)) {
		if !slices.Contains(known, name) {
			return fmt.Errorf("unknown section [%s]; known sections: editor, mcp, %s", name, strings.Join(known, ", "))
		}
	}
	return nil
}

// Section decodes the named table into target, rejecting any key the target does not
// declare. A table that is not in the file decodes as empty, leaving target untouched.
// Errors do not name the file.
func (file *File) Section(name string, target any) error {
	table, present := file.sections[name]
	if !present {
		return nil
	}
	// Decoding the table's own text, rather than the whole file, is what lets the metadata
	// say which keys of this section the target left unread.
	var encoded bytes.Buffer
	if err := toml.NewEncoder(&encoded).Encode(table); err != nil {
		return fmt.Errorf("[%s] %w", name, err)
	}
	metadata, err := toml.Decode(encoded.String(), target)
	if err != nil {
		return fmt.Errorf("[%s] %w", name, err)
	}
	if undecoded := metadata.Undecoded(); len(undecoded) > 0 {
		return fmt.Errorf("[%s] unknown key %q; check its spelling", name, undecoded[0].String())
	}
	return nil
}

// editorCommandFrom accepts one executable as a string, or an executable followed by its
// arguments as a list. A string is never split on spaces, because paths contain them.
func editorCommandFrom(key string, value any, fallback []string) ([]string, error) {
	var command []string
	switch typed := value.(type) {
	case nil:
		return fallback, nil
	case string:
		command = []string{typed}
	case []any:
		for _, element := range typed {
			text, isText := element.(string)
			if !isText {
				return nil, fmt.Errorf("[editor] %s must contain only strings, found %v", key, element)
			}
			command = append(command, text)
		}
	default:
		return nil, fmt.Errorf("[editor] %s must be a string or a list of strings, not %v", key, value)
	}
	if len(command) == 0 || command[0] == "" {
		return nil, fmt.Errorf("[editor] %s needs an executable as its first element", key)
	}
	return command, nil
}

// validateMCPAddress accepts an empty address, which leaves the tools unserved, and otherwise a
// loopback host with a port.
func validateMCPAddress(address string) error {
	if address == "" {
		return nil
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("[mcp] address %q must be a host and a port, such as \"127.0.0.1:7341\"", address)
	}
	if !IsLoopbackHost(host) {
		return fmt.Errorf("[mcp] address %q must use 127.0.0.1, ::1, or localhost, because the tools are served on this machine only", address)
	}
	if number, err := strconv.Atoi(port); err != nil || number < 1 || number > 65535 {
		return fmt.Errorf("[mcp] address %q needs a port from 1 to 65535, such as \"127.0.0.1:7341\"", address)
	}
	return nil
}

func validate(raw rawFile) (*File, error) {
	editorCommand, err := editorCommandFrom("command", raw.Editor.Command, defaultEditorCommand)
	if err != nil {
		return nil, err
	}
	textCommand, err := editorCommandFrom("text_command", raw.Editor.TextCommand, nil)
	if err != nil {
		return nil, err
	}
	if err := validateMCPAddress(raw.MCP.Address); err != nil {
		return nil, err
	}
	result := &File{
		MCP:             MCP{Address: raw.MCP.Address},
		Plugins:         raw.Plugins,
		RefreshInterval: defaultRefreshInterval,
		Editor: Editor{
			Name:        cmp.Or(raw.Editor.Name, defaultEditorName),
			Command:     editorCommand,
			TextCommand: textCommand,
		},
	}
	if raw.Plugins == nil {
		result.Plugins = defaultPlugins
	}
	if raw.RefreshInterval != "" {
		interval, err := time.ParseDuration(raw.RefreshInterval)
		if err != nil {
			return nil, fmt.Errorf(`refresh_interval %q is not a duration such as "90s" or "5m"`, raw.RefreshInterval)
		}
		if interval < time.Second {
			return nil, fmt.Errorf("refresh_interval %q must be at least one second", raw.RefreshInterval)
		}
		result.RefreshInterval = interval
	}
	return result, nil
}

// starterConfiguration is the commented file that --init writes. It shows every section, so
// it is the one place that has to change when a section gains a key.
const starterConfiguration = `# Configuration for prs, a board of open pull requests.

# Which parts of the board to show: "pull_requests", and optionally "agent_plans",
# "agent_sessions", "workflows", "events", and "watcher".
plugins = ["pull_requests"]
# plugins = ["pull_requests", "agent_plans", "agent_sessions", "workflows", "events", "watcher"]

# How often the board refreshes itself, as a Go duration such as "90s" or "5m", at least "1s".
refresh_interval = "3m"

# Where prs serves its tools to Claude Code and other agents, on this machine only. Default "", off.
# The host must be 127.0.0.1, ::1, or localhost, with a port. Add it to Claude Code with:
#   claude mcp add --transport http --scope user prs http://127.0.0.1:7341/mcp
# [mcp]
# address = "127.0.0.1:7341"

# The editor the "v" key opens a pull request's worktree in.
[editor]
name = "VS Code"   # shown in the help line
command = "code"
# The command may also be a list: the executable followed by its arguments. A single string is
# always one executable, even if it contains spaces.
# command = ["code", "--reuse-window"]
# Where comments, reviews, and descriptions are written. Leave it out to hand the terminal to $VISUAL or
# $EDITOR. A command runs beside prs instead, with the file's path added at the end; prs stays usable and
# reads the file when the command exits. For a kitty split (needs remote control on a socket in kitty.conf;
# see the README):
# text_command = ["kitty", "@", "launch", "--type=window", "--location=vsplit", "--cwd=current", "--wait-for-child-to-exit", "nvim"]

[pull_requests]
# Where pull requests come from. Only "github" is supported today. The settings for the
# provider live in the table named after it, below.
provider = "github"

# Local clones are expected at <clone_root>/<repository name>. A leading ~ is your home directory, and
# a relative path is from the directory of this file.
clone_root = "~/git"

# The order of the board, as tiers from first to last: "my_drafts", "my_awaiting_review",
# "my_reviewed", "review_requested", "others", and "others_drafts". A pull request is placed in
# the first listed tier it fits, and one that fits none comes last. Within a tier, and when the
# list is empty, pull requests are in order of last update. A pull request stacked on another
# one follows its parent either way.
# order = ["my_drafts", "my_awaiting_review", "my_reviewed", "review_requested", "others", "others_drafts"]

# The tiers whose pull requests agents may change through prs's tools, which is the hard limit for
# every agent. The tiers are the same as for order, but here a pull request counts when it fits any
# of them. An empty list lets agents change nothing. Widen it by adding tiers, such as "others".
# agent_tiers = ["my_drafts", "my_awaiting_review", "my_reviewed"]

[github]
# Required. Each entry is "owner/name"; the owners may differ.
repositories = ["your-organization/your-repository"]

# Optional. When set, the "t" key lists this team and its members to request a review from, and
# the board marks pull requests that are waiting on the team. Listing members needs gh to have
# the read:org scope.
# review_team = "engineering"

# Only read when "agent_plans" is in the plugins list above.
# [agent_plans]
# Required. Local checkouts whose apl documents (plans, research, handoffs) are listed. Each
# must contain a .apl directory, and no two may share a directory name. A leading ~ is your home
# directory, and a relative path is from the directory of this file.
# repositories = ["~/git/your-repository"]
# Where account names come from. Commit authors on the docs branch are turned into the accounts
# the pull request board shows; an author the provider cannot match shows the name git records.
# Only "github" is supported today; it uses the login of gh. Default "github".
# provider = "github"

# Only read when "agent_sessions" is in the plugins list above. Adds a 🤖 mark to the State column of
# the pull request board, and the "c" key, which writes a message in your editor and sends it to the session.
# [agent_sessions]
# Where sessions come from. Only "claude" is supported today; it uses the login of claude.
# provider = "claude"
# Model that relays each message to a session. A small model keeps a send to a few seconds.
# relay_model = "haiku"
# The command that opens a new terminal window or tab for a session that the start_session tool starts.
# prs adds the session's command line at the end and replaces {directory} in any argument with the pull
# request's checkout. The command must return once the window or tab is open, not run until the session
# ends; prs stops it after two minutes. Leave it out to turn start_session off. For a kitty tab (needs
# remote control on in kitty.conf; see the README):
# window_command = ["kitty", "@", "launch", "--type=tab", "--cwd={directory}", "/bin/zsh", "-lic", "exec \"$@\"", "zsh"]

# Only read when "watcher" is in the plugins list above. Needs [mcp] address above, because the
# watcher reads the board through prs's tools. It wakes an agent when a pull request's CI fails, a
# conflict appears, or changes are requested, to message the session working on it, and to turn on
# auto-merge for your approved pull requests. It never marks a pull request ready or merges it; it
# suggests those on its own tab, and you act on them with the pull request board's keys.
# [watcher]
# Where the agent comes from. Only "claude" is supported today; it uses the login of claude.
# provider = "claude"
# The model that runs each turn.
# model = "sonnet"
# How hard the model thinks: "low", "medium", "high", "xhigh", or "max". Empty passes no flag, which
# leaves it to claude.
# effort = ""
# The pull request tiers the watcher acts on and wakes for; see agent_tiers above for the names. A
# pull request outside them is only read, and its events do not wake the watcher. Agents are held to
# agent_tiers whatever this says, so a tier here that agent_tiers lacks cannot be acted on.
# tiers = ["my_drafts", "my_awaiting_review", "my_reviewed"]
# The watcher wakes for every event that boards and plugins report, except its own and those listed
# here. Each entry is a table with a board, a kind, or both; a missing one matches everything. The
# default ignores a pull request opening, leaving, and closing. Setting it replaces the default, and an
# empty list ignores nothing.
# ignored_events = [
#   { board = "pull_requests", kind = "opened" },
#   { board = "pull_requests", kind = "left" },
#   { board = "pull_requests", kind = "closed" },
# ]
# At most this many turns start in an hour, at least 1. Events wait for the next turn after that.
# max_turns_per_hour = 30
# A file of more instructions, after the watcher's own and before instructions below. A leading ~ is
# your home directory, and a relative path is from the directory of this file. It must exist at
# startup, and it is read again at the start of every turn, so edits apply without a restart.
# instructions_file = ""
# Added to the watcher's own instructions.
# instructions = ""

# Only read when "events" is in the plugins list above. The events board and the search_events tool
# read a history that is kept in a SQLite file, so it survives restarts and is shared by every prs
# that uses the same file.
# [events]
# Where the history is kept. A leading ~ is your home directory, and a relative path is from the
# directory of this file. Leave it out or empty to use $XDG_STATE_HOME/prs/events.db, or
# ~/.local/state/prs/events.db when XDG_STATE_HOME is not set. Its directory is created if missing.
# database = ""
# Events older than this many days are deleted when the history is first used and once a day
# after. 0 keeps them forever.
# keep_days = 30

# Only read when "workflows" is in the plugins list above. Every section is drawn side by side
# in one tab titled "Workflows".
# [workflows]
# Where runs come from. Only "github" is supported today; it uses the login of gh.
# provider = "github"
# Required. Each entry is "owner/name"; the owners may differ. A section can use its own list.
# repositories = ["your-organization/your-repository", "your-organization/another-repository"]
# How often a runs or merge queue section reloads while something in it is in progress, so that
# running workflows stay current. Otherwise the sections reload at the refresh_interval above, and
# so do sections of tabs that are not on screen. A Go duration, at least 1s; leave it out to use
# the refresh_interval above.
# refresh_interval = "30s"
# Workflows an agent may start through prs's tools, by name or file name, in any of the
# repositories above. Empty, the default, allows none.
# agent_workflows = []
#
# With no sections, one tab titled "Recent runs" lists every recent run.
#
# [[workflows.sections]]
# title = "Deploys"                  # required, and different for each section
# kind = "runs"                      # "runs" (the default) lists runs; "workflows" lists workflows;
#                                    # "merge_queue" lists queued pull requests
# workflows = ["Deploy", "deploy.yaml"]   # a workflow's name or its file name; empty means all
# status = ["queued", "running"]     # runs only: queued, running, succeeded, failed, cancelled
# trigger = ["push"]                 # push, pull_request, schedule, manual, merge_queue
# repositories = ["your-organization/your-repository"]   # replaces the list above for this section
# limit = 20                         # runs only: recent runs per named workflow, or per repository
#                                    # when no workflows are named; 1 to 100
#
# [[workflows.sections]]
# title = "CI"
# workflows = ["Checks"]
# trigger = ["pull_request"]
#
# [[workflows.sections]]
# title = "Scheduled"
# kind = "workflows"
# trigger = ["schedule"]
#
# A workflows section lists the workflows themselves. Press x on one that accepts manual runs to
# fill in its inputs and start it, after a confirmation.
# [[workflows.sections]]
# title = "Run command"
# kind = "workflows"
# workflows = ["Run Command"]
#
# A merge queue section takes only a title and, optionally, repositories.
# [[workflows.sections]]
# title = "Merge queue"
# kind = "merge_queue"

# Only read when "tickets" is in the plugins list above. It is the example plugin from
# docs/writing-a-plugin.md, which lists made-up tickets to show how a plugin is written.
# [tickets]
# Where a ticket's link points; the ticket's identifier is added at the end. Must start with
# "https://" or "http://". Default "https://tickets.example.com/browse/".
# url_prefix = "https://tickets.example.com/browse/"
`

// Starter is the commented configuration file that --init writes, which shows every setting.
func Starter() string { return starterConfiguration }

// WriteStarter never overwrites: the file is created exclusively, so an existing
// configuration is safe even if two runs race.
func WriteStarter(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists; not overwriting it", path)
	}
	if err != nil {
		return err
	}
	_, err = file.WriteString(starterConfiguration)
	return cmp.Or(err, file.Close())
}
