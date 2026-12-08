package workflows

import "time"

func runDuration(run Run) string {
	return durationText(run.duration(time.Now()))
}
