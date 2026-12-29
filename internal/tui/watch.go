package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

const retryDelay = time.Second

// streamEvents is client.StreamEvents.
type streamEvents func(ctx context.Context, last string, connected func(), changed func(api.Event)) (string, error)

// watch tells the model what changes, until ctx is done. The model then reads
// everything again instead of applying the event, so that what it shows can't
// drift away from what the daemon has.
func watch(ctx context.Context, stream streamEvents, send func(tea.Msg)) {
	last := ""
	for {
		var err error
		last, err = stream(ctx, last, func() { send(connection{}) }, func(e api.Event) { send(changedBy(e)) })
		if ctx.Err() != nil {
			return
		}
		send(connection{err})
		select {
		case <-ctx.Done():
			return
		case <-time.After(retryDelay):
		}
	}
}

func changedBy(e api.Event) changed {
	if e.Project == nil || strings.HasPrefix(string(e.Type), "project.") { // the list of projects shows it too
		return changed{}
	}
	return changed{*e.Project}
}
