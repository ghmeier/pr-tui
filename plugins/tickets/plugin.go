package tickets

import (
	"flag"

	"github.com/ghmeier/pr-tui/internal/plugin"
	"github.com/ghmeier/pr-tui/plugins/pullrequests"
)

func init() {
	plugin.Register(&ticketsPlugin{})
}

type ticketsPlugin struct{}

func (*ticketsPlugin) Name() string { return "tickets" }

func (*ticketsPlugin) Description() string {
	return "an example board of made-up tickets, from the plugin guide; needs nothing more."
}

func (*ticketsPlugin) Flags(*flag.FlagSet) {}

func (*ticketsPlugin) Setup(host *plugin.Host) error {
	settings, err := loadSettings(host.Section)
	if err != nil {
		return err
	}
	tracker := newTracker(settings)

	host.AddBoard(tracker.board())
	if host.Enabled(pullrequests.BoardName) {
		host.AddColumn(pullrequests.BoardName, tracker.pullRequestColumn())
		host.AddAction(pullrequests.BoardName, tracker.openTicketOfPullRequest())
	}
	return nil
}
