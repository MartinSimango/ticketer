package client

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// maxSilence is how long an event stream may say nothing before it is taken for
// lost. The daemon sends a heartbeat every 15 seconds.
const maxSilence = 45 * time.Second

var errSilence = errors.New("it has gone silent")

// StreamEvents follows the events of every project until ctx is done or the
// stream ends, which it always reports as an error. To go on without missing
// any, call it again after a second, with the id it returned as last; the first
// time, last is "".
//
// It calls connected when the stream is open. What changed from then on reaches
// changed, but what changed since last may not, so read everything shown again.
// Neither may block for long.
func (c *Client) StreamEvents(ctx context.Context, last string, connected func(), changed func(api.Event)) (string, error) {
	reading, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	silence := time.AfterFunc(c.maxSilence, func() { cancel(errSilence) })
	defer silence.Stop()
	broken := func(err error) error {
		if ctx.Err() == nil && context.Cause(reading) == errSilence {
			err = &url.Error{Op: http.MethodGet, Err: errSilence}
		}
		return err
	}

	params := api.StreamEventsParams{}
	if last != "" {
		params.LastEventID = &last
	}
	res, err := c.streams.StreamEvents(reading, &params)
	if err != nil {
		return last, c.unreachable(broken(err))
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		_, err := c.read(res, nil)
		if err == nil {
			err = c.unexpected(res)
		}
		return last, err
	}
	if kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type")); kind != "text/event-stream" {
		return last, c.unexpected(res)
	}
	connected()

	// A block is some lines "name: value", ended by an empty line.
	var id, name, data string
	lines := bufio.NewReader(res.Body)
	for {
		line, err := lines.ReadString('\n')
		if err != nil { // a block that isn't complete doesn't count
			if err == io.EOF {
				err = errors.New("it ended the stream of events")
			}
			return last, c.unreachable(broken(&url.Error{Op: http.MethodGet, Err: err}))
		}
		silence.Reset(c.maxSilence)
		field, value, _ := strings.Cut(strings.TrimRight(line, "\r\n"), ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "id":
			id = value
		case "event":
			name = value
		case "data":
			data = value // the API sends one line
		case "":
			if line[0] == ':' {
				continue // a comment, such as the heartbeat
			}
			if name == "" && data != "" {
				var e api.Event
				if json.Unmarshal([]byte(data), &e) != nil {
					return last, c.unexpected(res)
				}
				changed(e)
			}
			if id != "" {
				last = id
			}
			id, name, data = "", "", ""
		}
	}
}
