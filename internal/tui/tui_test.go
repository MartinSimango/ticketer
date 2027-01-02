//go:build unit

package tui

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/handler"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// ui is the model with the real API behind it, and no terminal.
type ui struct {
	t *testing.T
	m *model
	c *client.Client // someone else's, for the same data

	runs string // the agents, as the API gives them, if the test makes them up

	down   atomic.Bool // the API hangs up
	broken atomic.Bool // it answers with an error
	writes []string    // the requests that change something, with their bodies

	// The commands that haven't run yet. While held, they only do when asked.
	waiting []tea.Cmd
	held    bool
	quit    bool
}

var errDown = errors.New("Ticketer doesn't answer")

func newUI(t *testing.T) *ui {
	t.Helper()
	s := testsupport.NewStore(t)
	routes := handler.NewHandler(handler.Services{
		Projects:  service.NewProjectService(s),
		Columns:   service.NewColumnService(s),
		Sources:   service.NewSourceService(s),
		Questions: service.NewQuestionService(s),
		Agents:    service.NewAgentService(s),
		Tickets:   service.NewTicketService(s),
		Events:    service.NewEventService(s),
	}, s).Routes()
	u := &ui{t: t}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case u.down.Load():
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
			return
		case u.broken.Load():
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"code":"internal","message":"something went wrong"}`)
			return
		case u.runs != "" && r.URL.Path == "/api/v1/agent-runs":
			_, _ = io.WriteString(w, u.runs)
			return
		case u.runs != "" && strings.HasSuffix(r.URL.Path, "/stop"):
			u.writes = append(u.writes, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/api/v1"))
			_, _ = io.WriteString(w, `{"id":"7","ticket":"WEB-001","agent":"codex","status":"started","state":"stopped","ended_at":"2026-01-02T03:04:05.000Z"}`)
			return
		case r.Method != http.MethodGet:
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(strings.NewReader(string(body)))
			u.writes = append(u.writes, strings.TrimSpace(r.Method+" "+strings.TrimPrefix(r.URL.Path, "/api/v1")+" "+string(body)))
		}
		routes.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	other := httptest.NewServer(routes)
	t.Cleanup(other.Close)
	u.c = must[*client.Client](t)(client.New(other.URL))
	u.m = newModel(t.Context(), must[*client.Client](t)(client.New(srv.URL)))
	return u
}

// start opens the UI in a terminal of this size.
func (u *ui) start(width, height int) *ui {
	u.t.Helper()
	u.run(u.m.Init())
	u.send(tea.WindowSizeMsg{Width: width, Height: height})
	return u
}

func (u *ui) send(msg tea.Msg) {
	u.t.Helper()
	_, cmd := u.m.Update(msg)
	u.run(cmd)
	u.check()
}

// run runs a command, and those that follow from it, to the end.
func (u *ui) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	u.waiting = append(u.waiting, cmd)
	for !u.held && len(u.waiting) > 0 {
		u.step()
	}
}

// step runs the first waiting command.
func (u *ui) step() {
	cmd := u.waiting[0]
	u.waiting = u.waiting[1:]
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		u.waiting = append(u.waiting, msg...)
	case tea.QuitMsg:
		u.quit = true
	default:
		if strings.HasPrefix(reflect.TypeOf(msg).PkgPath(), "charm.land/") {
			return // for Bubble Tea itself
		}
		_, next := u.m.Update(msg)
		u.waiting = append(u.waiting, next)
		u.check()
	}
}

// release lets the held commands run.
func (u *ui) release() {
	u.held = false
	u.run(func() tea.Msg { return nil })
}

var specialKeys = map[string]tea.KeyPressMsg{
	"enter": {Code: tea.KeyEnter}, "esc": {Code: tea.KeyEscape}, "tab": {Code: tea.KeyTab},
	"shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift}, "space": {Code: tea.KeySpace, Text: " "},
	"up": {Code: tea.KeyUp}, "down": {Code: tea.KeyDown}, "left": {Code: tea.KeyLeft}, "right": {Code: tea.KeyRight},
	"home": {Code: tea.KeyHome}, "end": {Code: tea.KeyEnd}, "pgup": {Code: tea.KeyPgUp}, "pgdown": {Code: tea.KeyPgDown},
	"backspace": {Code: tea.KeyBackspace},
	"ctrl+c":    {Code: 'c', Mod: tea.ModCtrl}, "ctrl+s": {Code: 's', Mod: tea.ModCtrl}, "ctrl+u": {Code: 'u', Mod: tea.ModCtrl},
}

// press presses keys, given by name or as the character they type.
func (u *ui) press(keys ...string) {
	u.t.Helper()
	for _, k := range keys {
		key, ok := specialKeys[k]
		if !ok {
			key = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		}
		require.Equal(u.t, k, strings.Replace(key.String(), " ", "space", 1))
		u.send(key)
	}
}

func (u *ui) typeText(text string) {
	u.t.Helper()
	for _, r := range text {
		u.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// screen is what is on the screen, without colours.
func (u *ui) screen() string { return ansi.Strip(u.m.View().Content) }

// check makes sure that the screen has the right size and nothing that could
// harm the terminal, whatever happened.
func (u *ui) check() {
	u.t.Helper()
	m := u.m
	if m.width == 0 {
		return
	}
	v := m.View()
	assert.True(u.t, v.AltScreen)
	lines := strings.Split(ansi.Strip(v.Content), "\n")
	assert.LessOrEqual(u.t, len(lines), m.height, "%s", v.Content)
	for _, l := range lines {
		if w := m.cells.StringWidth(l); w > m.width {
			u.t.Errorf("%d cells in a terminal of %d: %q", w, m.width, l)
		}
	}
	assert.NotRegexp(u.t, "[\x00-\x09\x0b-\x1f\x7f\u0080-\u009f\u202a-\u202e\u2028]", strings.Join(lines, "\n"))
	if v.Cursor != nil {
		assert.Less(u.t, v.Cursor.X, m.width)
		assert.Less(u.t, v.Cursor.Y, m.height)
		assert.GreaterOrEqual(u.t, v.Cursor.Y, 1)
	}
}

func (u *ui) sees(texts ...string) {
	u.t.Helper()
	for _, text := range texts {
		assert.Contains(u.t, u.screen(), text)
	}
}

func (u *ui) misses(texts ...string) {
	u.t.Helper()
	for _, text := range texts {
		assert.NotContains(u.t, u.screen(), text)
	}
}

// closed checks that nothing is open over the board.
func (u *ui) closed() {
	u.t.Helper()
	assert.False(u.t, u.m.modal(), "%s", u.screen())
	assert.Equal(u.t, boardScreen, u.m.screen)
	u.misses("╭─ ")
}

// on checks which ticket is selected, and in which column.
func (u *ui) on(column, ticket string) {
	u.t.Helper()
	c := u.m.cursor()
	assert.Equal(u.t, [2]string{column, ticket}, [2]string{c.column, c.ticket})
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		require.NoError(t, err)
		return v
	}
}

func (u *ui) project(key, name string) {
	u.t.Helper()
	must[api.Project](u.t)(u.c.CreateProject(u.t.Context(), api.ProjectCreate{Key: key, Name: name}))
}

func (u *ui) ticket(status, title string) api.Ticket {
	u.t.Helper()
	return must[api.Ticket](u.t)(u.c.CreateTicket(u.t.Context(), api.TicketCreate{Project: "WEB", Title: title, Status: &status}))
}

func (u *ui) get(id string) api.Ticket {
	u.t.Helper()
	return must[api.Ticket](u.t)(u.c.GetTicket(u.t.Context(), id))
}

// board has the project WEB with tickets 1 to 3 in todo, 4 in progress and 5
// in the backlog.
func board(t *testing.T) *ui {
	t.Helper()
	u := newUI(t)
	u.project("WEB", "Web App")
	for i := range 3 {
		u.ticket("todo", fmt.Sprintf("Todo %d", i+1))
	}
	u.ticket("in_progress", "Doing")
	u.ticket("backlog", "Later")
	return u.start(80, 24)
}
