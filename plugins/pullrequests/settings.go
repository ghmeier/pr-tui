package pullrequests

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/ghmeier/pr-tui/internal/config"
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
}

// loadSettings reads the [pull_requests] table.
func loadSettings(decodeSection SectionDecoder) (boardSettings, error) {
	var section struct {
		Provider  string   `toml:"provider"`
		CloneRoot string   `toml:"clone_root"`
		Order     []string `toml:"order"`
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
	cloneRoot, err := config.ExpandHome(cmp.Or(section.CloneRoot, defaultCloneRoot))
	if err != nil {
		return boardSettings{}, fmt.Errorf("[%s] clone_root: %w", pluginName, err)
	}
	order, err := parseOrder(section.Order)
	if err != nil {
		return boardSettings{}, err
	}
	return boardSettings{ProviderName: providerName, CloneRoot: cloneRoot, Order: order}, nil
}

func parseOrder(names []string) ([]tier, error) {
	var order []tier
	for _, name := range names {
		candidate := tier(name)
		if !slices.Contains(allTiers, candidate) {
			return nil, fmt.Errorf("[%s] order: %q is not a tier; the tiers are %s", pluginName, name, tierNames())
		}
		if slices.Contains(order, candidate) {
			return nil, fmt.Errorf("[%s] order: %q is listed more than once; the tiers are %s", pluginName, name, tierNames())
		}
		order = append(order, candidate)
	}
	return order, nil
}

func tierNames() string {
	names := make([]string, len(allTiers))
	for index, name := range allTiers {
		names[index] = string(name)
	}
	return strings.Join(names, ", ")
}

func movedKeyError(key, providerName string) error {
	return fmt.Errorf("[%s] %s now belongs under [%s], the table named after the provider", pluginName, key, providerName)
}
