//go:build unit

package tui

import (
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

func TestWatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		web := "WEB"
		var lasts []string
		var got []tea.Msg
		start := time.Now()
		done := make(chan struct{})
		go func() {
			defer close(done)
			watch(ctx, func(ctx context.Context, last string, connected func(), changed func(api.Event)) (string, error) {
				lasts = append(lasts, last)
				switch len(lasts) {
				case 1, 3: // it isn't there
					return last, errDown
				case 2:
					connected()
					changed(api.Event{Project: &web, Type: api.TicketMoved})
					changed(api.Event{Project: &web, Type: api.ProjectUpdated})
					return "7", io.EOF
				}
				connected()
				<-ctx.Done()
				return last, ctx.Err()
			}, func(msg tea.Msg) { got = append(got, msg) })
		}()
		time.Sleep(time.Minute)
		cancel()
		<-done
		assert.Equal(t, time.Minute, time.Since(start), "it stops at once")
		assert.Equal(t, []string{"", "", "7", "7"}, lasts)
		assert.Equal(t, []tea.Msg{connection{errDown}, connection{}, changed{"WEB"}, changed{""}, connection{io.EOF},
			connection{errDown}, connection{}}, got)
	})
}
