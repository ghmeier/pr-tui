package agentplans

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ghmeier/pr-tui/internal/config/configtest"
)

// checkoutIn makes a directory named name with an .apl directory inside the given parent.
func checkoutIn(t *testing.T, parent, name string) string {
	t.Helper()
	path := filepath.Join(parent, name)
	if err := os.MkdirAll(filepath.Join(path, ".apl"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func loadSettingsFor(t *testing.T, repositories ...string) (settings, error) {
	t.Helper()
	quoted := make([]string, len(repositories))
	for index, repository := range repositories {
		quoted[index] = fmt.Sprintf("%q", repository)
	}
	text := "[agent_plans]\nrepositories = [" + strings.Join(quoted, ", ") + "]\n"
	return loadSettings(configtest.Load(t, text).Section, configtest.ResolveIn(t.TempDir()))
}

func assertRejected(t *testing.T, err error, fragments ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error naming %v", fragments)
	}
	for _, fragment := range append([]string{"[agent_plans] repositories"}, fragments...) {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("error %q does not mention %q", err, fragment)
		}
	}
}

func TestSettingsReadEachCheckoutWithItsBaseNameAsItsName(t *testing.T) {
	parent := t.TempDir()
	first, second := checkoutIn(t, parent, "storefront"), checkoutIn(t, parent, "warehouse")

	loaded, err := loadSettingsFor(t, first, second)

	if err != nil {
		t.Fatal(err)
	}
	expected := [][2]string{{"storefront", first}, {"warehouse", second}}
	var found [][2]string
	for _, loadedCheckout := range loaded.checkouts {
		found = append(found, [2]string{loadedCheckout.name, loadedCheckout.path})
	}
	if !reflect.DeepEqual(found, expected) {
		t.Fatalf("checkouts = %v, expected %v", found, expected)
	}
}

func TestSettingsExpandALeadingTildeInACheckoutPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := checkoutIn(t, home, "storefront")

	loaded, err := loadSettingsFor(t, "~/storefront")

	if err != nil || len(loaded.checkouts) != 1 || loaded.checkouts[0].path != path {
		t.Fatalf("checkouts = %v, error = %v", loaded.checkouts, err)
	}
}

func TestSettingsFindARelativeCheckoutFromTheConfigurationDirectory(t *testing.T) {
	directory := t.TempDir()
	path := checkoutIn(t, directory, "storefront")

	loaded, err := loadSettings(configtest.Load(t, "[agent_plans]\nrepositories = [\"storefront\"]\n").Section, configtest.ResolveIn(directory))

	if err != nil || len(loaded.checkouts) != 1 || loaded.checkouts[0].path != path {
		t.Fatalf("checkouts = %v, error = %v, expected %q", loaded.checkouts, err, path)
	}
}

func TestSettingsRejectAMissingTable(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "").Section, configtest.ResolveIn(t.TempDir()))

	assertRejected(t, err, "at least one")
}

func TestSettingsRejectAnEmptyList(t *testing.T) {
	_, err := loadSettingsFor(t)

	assertRejected(t, err, "at least one")
}

func TestSettingsRejectAPathThatDoesNotExist(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")

	_, err := loadSettingsFor(t, missing)

	assertRejected(t, err, missing)
}

func TestSettingsRejectADirectoryWithoutAnAplDirectory(t *testing.T) {
	bare := t.TempDir()

	_, err := loadSettingsFor(t, bare)

	assertRejected(t, err, bare, ".apl")
}

func TestSettingsAcceptAnAplDirectoryThatIsASymbolicLink(t *testing.T) {
	parent := t.TempDir()
	main := checkoutIn(t, parent, "storefront")
	worktree := filepath.Join(parent, "storefront.feature")
	if err := os.Mkdir(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(main, ".apl"), filepath.Join(worktree, ".apl")); err != nil {
		t.Fatal(err)
	}

	_, err := loadSettingsFor(t, worktree)

	if err != nil {
		t.Fatal(err)
	}
}

func TestSettingsRejectTwoCheckoutsWithTheSameBaseName(t *testing.T) {
	first, second := checkoutIn(t, t.TempDir(), "storefront"), checkoutIn(t, t.TempDir(), "storefront")

	_, err := loadSettingsFor(t, first, second)

	assertRejected(t, err, first, second, `"storefront"`)
}

func TestSettingsRejectAnUnknownKey(t *testing.T) {
	_, err := loadSettings(configtest.Load(t, "[agent_plans]\nrepos = []\n").Section, configtest.ResolveIn(t.TempDir()))

	if err == nil || !strings.Contains(err.Error(), "repos") {
		t.Fatalf("error = %v", err)
	}
}

func TestSettingsDefaultTheProviderToGitHubAndReadAConfiguredOne(t *testing.T) {
	checkout := checkoutIn(t, t.TempDir(), "storefront")

	defaulted, defaultError := loadSettingsFor(t, checkout)
	configured, configuredError := loadSettings(configtest.Load(t, fmt.Sprintf("[agent_plans]\nrepositories = [%q]\nprovider = \"gitea\"\n", checkout)).Section, configtest.ResolveIn(t.TempDir()))

	if defaultError != nil || configuredError != nil {
		t.Fatalf("errors = %v and %v", defaultError, configuredError)
	}
	if defaulted.providerName != "github" || configured.providerName != "gitea" {
		t.Fatalf("provider names = %q and %q", defaulted.providerName, configured.providerName)
	}
}

func TestAnUnknownProviderIsAnErrorNamingTheTableAndTheSupportedProviders(t *testing.T) {
	installFakeApl(t, false)

	_, err := newProvider("gitea")

	if err == nil || !strings.Contains(err.Error(), "[agent_plans]") || !strings.Contains(err.Error(), "gitea") || !strings.Contains(err.Error(), "github") {
		t.Fatalf("error = %v", err)
	}
}
