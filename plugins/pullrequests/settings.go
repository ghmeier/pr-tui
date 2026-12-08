package pullrequests

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

const (
	defaultProviderName = "github"
	defaultCloneRoot    = "~/git"
)

// boardSettings is what the board needs besides its provider.
type boardSettings struct {
	// ProviderName selects the provider; the provider reads its own table of the file.
	ProviderName string
	CloneRoot    string
	// Order lists the tiers the board is arranged by, first to last. It is empty to keep the
	// board in order of last update.
	Order []tier
	// AgentTiers are the tiers whose pull requests agents may change through prs's tools.
	AgentTiers []tier
}

// defaultAgentTiers are the tiers of the viewer's own pull requests.
var defaultAgentTiers = []tier{tierMyDrafts, tierMyAwaitingReview, tierMyReviewed}

// DefaultAgentTierNames are the names of the tiers that agents may change when agent_tiers is not
// set, for settings of other plugins that default to the same tiers.
func DefaultAgentTierNames() []string {
	names := make([]string, len(defaultAgentTiers))
	for index, name := range defaultAgentTiers {
		names[index] = string(name)
	}
	return names
}

// loadSettings reads the [pull_requests] table.
func loadSettings(decodeSection SectionDecoder, resolvePath func(path string) (string, error)) (boardSettings, error) {
	var section struct {
		Provider  string   `toml:"provider"`
		CloneRoot string   `toml:"clone_root"`
		Order     []string `toml:"order"`
		// AgentTiers is a pointer so that a missing key, which means the default, differs from an
		// empty list, which means agents may change nothing.
		AgentTiers *[]string `toml:"agent_tiers"`
		// These two were settings of this table before each provider got a table of its own.
		// They are decoded only so that they can be refused with a pointer to the new table.
		Repositories any `toml:"repositories"`
		ReviewTeam   any `toml:"review_team"`
	}
	if err := decodeSection(pluginName, &section); err != nil {
		return boardSettings{}, err
	}
	providerName := cmp.Or(section.Provider, defaultProviderName)
	if section.Repositories != nil {
		return boardSettings{}, movedKeyError("repositories", providerName)
	}
	if section.ReviewTeam != nil {
		return boardSettings{}, movedKeyError("review_team", providerName)
	}
	cloneRoot, err := resolvePath(cmp.Or(section.CloneRoot, defaultCloneRoot))
	if err != nil {
		return boardSettings{}, fmt.Errorf("[%s] clone_root: %w", pluginName, err)
	}
	order, err := parseTiers("order", section.Order)
	if err != nil {
		return boardSettings{}, err
	}
	agentTiers := slices.Clone(defaultAgentTiers)
	if section.AgentTiers != nil {
		if agentTiers, err = parseTiers("agent_tiers", *section.AgentTiers); err != nil {
			return boardSettings{}, err
		}
	}
	return boardSettings{ProviderName: providerName, CloneRoot: cloneRoot, Order: order, AgentTiers: agentTiers}, nil
}

// CheckTierNames refuses a name that is not a tier, or one listed twice, with an error that names
// the key of the table that holds the list.
func CheckTierNames(table, key string, names []string) error {
	for position, name := range names {
		if !slices.Contains(allTiers, tier(name)) {
			return fmt.Errorf("[%s] %s: %q is not a tier; the tiers are %s", table, key, name, strings.Join(TierNames(), ", "))
		}
		if slices.Contains(names[:position], name) {
			return fmt.Errorf("[%s] %s: %q is listed more than once; the tiers are %s", table, key, name, strings.Join(TierNames(), ", "))
		}
	}
	return nil
}

// parseTiers reads the list of tier names that the key holds.
func parseTiers(key string, names []string) ([]tier, error) {
	if err := CheckTierNames(pluginName, key, names); err != nil {
		return nil, err
	}
	var tiers []tier
	for _, name := range names {
		tiers = append(tiers, tier(name))
	}
	return tiers, nil
}

func movedKeyError(key, providerName string) error {
	return fmt.Errorf("[%s] %s now belongs under [%s], the table named after the provider", pluginName, key, providerName)
}
