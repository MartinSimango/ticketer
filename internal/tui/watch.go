package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

const retryDelay = time.Second

// recountEvery is how often the tokens of agents at work are read.
const recountEvery = 10 * time.Second

// streamEvents is client.StreamEvents.
type streamEvents func(ctx context.Context, last string, connected func(), changed func(api.Event)) (string, error)

// tick sends recount now and then, until ctx is done.
func tick(ctx context.Context, send func(tea.Msg)) {
	ticker := time.NewTicker(recountEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			send(recount{})
		}
	}
}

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
