package tui

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MartinSimango/ticketer/internal/agentkind"
	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

type screen int

const (
	boardScreen screen = iota
	detailsScreen
	projectsScreen
	helpScreen
	searchScreen
)

// model is all of the UI's state. Only Bubble Tea's event loop uses it.
// Commands run in other goroutines, so they get copies of what they need.
type model struct {
	ctx context.Context
	api *client.Client

	width, height int
	cells         ansi.Method // how wide the terminal shows characters
	style         styles

	// What the daemon has.
	projects []api.Project
	project  api.Project // the one shown
	columns  []api.Column
	sources  []api.Source
	tickets  []api.Ticket
	agents   map[string]api.AgentRun // by ticket: see client.CurrentRuns
	loaded   bool
	// Moves without an answer yet. They show already.
	moves []move
	// The tickets by column, in order and with those moves.
	cards map[string][]api.Ticket

	wanted  string // key of the project to load, or "" for the first
	jobs    []job
	working bool // a job is running
	writes  int  // jobs without an answer that change something
	leaving bool // quit once those are done

	screen  screen
	backlog bool      // the columns off the board show, not those on it
	cursors [2]cursor // on the board, and off it
	form    *form     // open over the screen
	ask     *question // needs an answer first
	details details
	drawn   markdown // the description of the details
	search  *search  // open, or behind a ticket opened from it
	scroll  int      // of the details and the help
	picked  int      // in the list of projects
	notice  string   // the last thing that happened, until the next key
	failed  bool     // it went wrong
	loading bool     // it is about loading, so the next load that works ends it
	offline string   // why changes by others don't arrive, or "" if they do
}

type move struct{ ticket, column string }

// question is asked before something is lost.
type question struct {
	text string
	yes  func() tea.Cmd
}

// job is a call of the API. They run one at a time and in order, so a slow
// answer can't undo a later change. A job without run loads the project.
type job struct{ run func() tea.Msg }

type (
	// answer is the message of a job that is done.
	answer struct {
		write bool
		msg   tea.Msg
	}
	loaded struct {
		wanted   string
		projects []api.Project
		project  api.Project
		columns  []api.Column
		sources  []api.Source
		tickets  []api.Ticket
		agents   []api.AgentRun
		err      error
	}
	moved struct {
		ticket api.Ticket
		err    error
	}
	deleted struct {
		id  string
		err error
	}
	stopped struct {
		run api.AgentRun
		err error
	}
	saved struct {
		ticket api.Ticket
		err    error
	}

	// changed says that something changed in a project, or in any if it is "".
	changed struct{ project string }
	// recount says that some time has passed. What an agent uses gives no event.
	recount struct{}
	// connection says that changes arrive from now on, or why they don't.
	connection struct{ err error }
)

func newModel(ctx context.Context, c *client.Client) *model {
	return &model{ctx: ctx, api: c, cells: ansi.WcWidth, style: newStyles(onEither)}
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, m.reload())
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.handle(msg)
	m.settle()
	return m, cmd
}

func (m *model) handle(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.style = newStyles(onLight)
		if msg.IsDark() {
			m.style = newStyles(onDark)
		}
		m.drawn = markdown{}
	case tea.ModeReportMsg:
		// The renderer decides the same way.
		if msg.Mode == ansi.ModeUnicodeCore &&
			slices.Contains([]ansi.ModeSetting{ansi.ModeReset, ansi.ModeSet, ansi.ModePermanentlySet}, msg.Value) {
			m.cells = ansi.GraphemeWidth
			m.drawn = markdown{}
		}
	case tea.KeyPressMsg:
		return m.key(msg)
	case answer:
		return m.answered(msg)
	case changed:
		if msg.project == "" || msg.project == m.project.Key {
			return m.reload()
		}
	case recount:
		if m.offline == "" && slices.ContainsFunc(slices.Collect(maps.Values(m.agents)), client.AtWork) {
			return m.reload()
		}
	case connection:
		if msg.err != nil {
			m.offline = msg.err.Error()
			var unreachable *client.UnreachableError
			if errors.As(msg.err, &unreachable) { // why doesn't fit, nor matter
				m.offline = "Ticketer doesn't answer at " + unreachable.URL
			}
			break
		}
		m.offline = ""
		return m.reload()
	default:
		switch { // pasted text, for example
		case m.ask != nil:
		case m.form != nil:
			return m.form.update(msg)
		case m.screen == searchScreen && !m.tooSmall():
			return m.searchText(msg)
		}
	}
	return nil
}

func (m *model) say(text string)  { m.notice, m.failed, m.loading = text, false, false }
func (m *model) fail(text string) { m.notice, m.failed, m.loading = text, true, false }

// explain is an error with everything the API says about it.
func explain(err error) string {
	var refused *client.Error
	if errors.As(err, &refused) && len(refused.Fields) > 1 {
		var all []string
		for _, f := range refused.Fields {
			all = append(all, f.Message)
		}
		return strings.Join(all, ". ")
	}
	return err.Error()
}

// reload reads everything again, unless that is waiting to happen already.
func (m *model) reload() tea.Cmd {
	if slices.ContainsFunc(m.jobs, isLoad) {
		return nil
	}
	return m.enqueue(job{})
}

// write queues a call that changes something. run gives the message about it.
func (m *model) write(run func() tea.Msg) tea.Cmd {
	m.writes++
	return m.enqueue(job{run})
}

func isLoad(j job) bool { return j.run == nil }

func (m *model) enqueue(j job) tea.Cmd {
	m.jobs = append(m.jobs, j)
	return m.next()
}

// next starts the next job, unless one is running.
func (m *model) next() tea.Cmd {
	if m.working || len(m.jobs) == 0 {
		return nil
	}
	j := m.jobs[0]
	m.jobs = m.jobs[1:]
	m.working = true
	if !isLoad(j) {
		return func() tea.Msg { return answer{true, j.run()} }
	}
	ctx, c, wanted := m.ctx, m.api, m.wanted
	return func() tea.Msg { return answer{false, load(ctx, c, wanted)} }
}

// load reads the wanted project, or the first one if there is no such project.
func load(ctx context.Context, c *client.Client, wanted string) loaded {
	out := loaded{wanted: wanted}
	if out.projects, out.err = c.ListProjects(ctx); out.err != nil || len(out.projects) == 0 {
		return out
	}
	i := slices.IndexFunc(out.projects, func(p api.Project) bool { return p.Key == wanted })
	out.project = out.projects[max(0, i)]
	if out.columns, out.err = c.ListColumns(ctx, out.project.Key); out.err != nil {
		return out
	}
	// A daemon from before 0.9.0, which is still running, knows no sources.
	var failed *client.Error
	if out.sources, out.err = c.ListSources(ctx, out.project.Key); errors.As(out.err, &failed) && failed.Status == http.StatusNotFound {
		out.err = nil
	}
	if out.err != nil {
		return out
	}
	if out.agents, out.err = c.ListAgentRuns(ctx, api.ListAgentRunsParams{Project: &out.project.Key}); errors.As(out.err, &failed) && failed.Status == http.StatusNotFound {
		out.err = nil // the same for one from before 0.10.0
	}
	if out.err != nil {
		return out
	}
	out.tickets, out.err = c.ListTickets(ctx, api.ListTicketsParams{Project: &out.project.Key})
	return out
}

func (m *model) answered(a answer) tea.Cmd {
	m.working = false
	if a.write {
		m.writes--
	}
	switch msg := a.msg.(type) {
	case loaded:
		m.show(msg)
	case moved:
		ticket := m.moves[0].ticket
		m.moves = m.moves[1:]
		if msg.err != nil {
			followed := m.cursor().ticket == ticket
			cmd := m.refused("Not moved. ", msg.err)
			if slug, i := m.find(ticket); followed && i >= 0 {
				m.follow(m.cards[slug][i])
			}
			return cmd
		}
		m.replace(msg.ticket)
	case deleted:
		if msg.err != nil {
			return m.refused("Not deleted. ", msg.err)
		}
		m.remove(msg.id)
		if m.screen == detailsScreen && m.details.ticket.Id == msg.id {
			m.screen = m.details.from
		}
		m.say("Deleted " + msg.id)
	case stopped:
		if msg.err != nil {
			return m.refused("Not stopped. ", msg.err)
		}
		m.agents[msg.run.Ticket] = msg.run
		m.say("Stopped " + agentkind.Title(string(msg.run.Agent)) + " on " + msg.run.Ticket)
	case saved:
		if msg.err != nil {
			m.leaving = false
			m.form.saving = false
			m.form.err = "Not saved. " + explain(msg.err)
			break
		}
		verb := "Saved "
		if m.form.base == nil {
			verb = "Created "
		}
		m.say(verb + msg.ticket.Id)
		m.form = nil
		m.replace(msg.ticket)
		m.follow(msg.ticket)
	}
	if m.leaving && m.writes == 0 {
		return tea.Quit
	}
	return m.next()
}

// refused undoes a change that failed. What is shown may be out of date.
func (m *model) refused(what string, err error) tea.Cmd {
	m.leaving = false
	m.fail(what + explain(err))
	m.arrange()
	return tea.Batch(m.next(), m.reload())
}

// show replaces what is on the screen with what the daemon has now.
func (m *model) show(l loaded) {
	if l.wanted != m.wanted {
		return // another project was picked since, and its load is waiting
	}
	if l.err != nil {
		m.wanted = m.project.Key
		if m.notice == "" || !m.failed { // else that says more
			m.fail("Couldn't load the tickets. " + explain(l.err))
			m.loading = true
		}
		return
	}
	if m.loading {
		m.notice = ""
	}
	selected := m.cursor().ticket
	m.projects, m.project, m.columns, m.sources, m.tickets = l.projects, l.project, l.columns, l.sources, l.tickets
	m.agents = client.CurrentRuns(l.agents)
	m.wanted, m.loaded = l.project.Key, true
	m.arrange()
	m.details.refresh(m.tickets)
	if m.form != nil {
		m.form.refresh(m.tickets)
	}

	if l.wanted != l.project.Key { // it is another project than before
		m.cursors = [2]cursor{}
		if l.wanted != "" {
			m.fail("Project " + l.wanted + " was deleted")
		}
	} else if selected != "" {
		if slug, i := m.find(selected); i < 0 {
			m.fail(selected + " was deleted")
		} else if column := m.column(slug); column.OnBoard == m.backlog {
			m.say(selected + " was moved to " + column.Name)
		}
	}
}

// replace puts a ticket as the API returned it in place of what is shown.
func (m *model) replace(t api.Ticket) {
	m.tickets = append(slices.DeleteFunc(m.tickets, func(old api.Ticket) bool { return old.Id == t.Id }), t)
	m.arrange()
	m.details.refresh(m.tickets)
}

func (m *model) remove(id string) {
	m.tickets = slices.DeleteFunc(m.tickets, func(t api.Ticket) bool { return t.Id == id })
	m.arrange()
}

// arrange works out cards, and what a search finds in them.
func (m *model) arrange() {
	m.cards = map[string][]api.Ticket{}
	for _, t := range m.tickets {
		m.cards[t.Status] = append(m.cards[t.Status], t)
	}
	for _, cards := range m.cards {
		slices.SortStableFunc(cards, func(a, b api.Ticket) int { return cmp.Compare(a.Position, b.Position) })
	}
	for _, mv := range m.moves {
		if from, i := m.find(mv.ticket); i >= 0 {
			t := m.cards[from][i]
			t.Status = mv.column
			m.cards[from] = slices.Delete(m.cards[from], i, i+1)
			m.cards[mv.column] = append(m.cards[mv.column], t)
		}
	}
	m.look()
}

// find returns the column a ticket is in and its place there, or -1.
func (m *model) find(id string) (column string, i int) {
	for slug, cards := range m.cards {
		if i := slices.IndexFunc(cards, func(t api.Ticket) bool { return t.Id == id }); i >= 0 {
			return slug, i
		}
	}
	return "", -1
}

// column returns the column with a slug, or an empty one.
func (m *model) column(slug string) api.Column {
	if i := columnIndex(m.columns, slug); i >= 0 {
		return m.columns[i]
	}
	return api.Column{Slug: slug, Name: slug}
}

// source is the name of the source with this slug, or nothing for none.
func (m *model) source(slug string) string {
	i := slices.IndexFunc(m.sources, func(s api.Source) bool { return s.Slug == slug })
	if i < 0 {
		return slug
	}
	return m.sources[i].Name
}

func columnIndex(columns []api.Column, slug string) int {
	return slices.IndexFunc(columns, func(c api.Column) bool { return c.Slug == slug })
}

// key handles a key, wherever it goes.
func (m *model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	switch {
	case k == "ctrl+c":
		return m.quit()
	case m.tooSmall():
		return nil // nobody could see what it does
	case m.ask != nil:
		switch k {
		case "y", "Y":
			yes := m.ask.yes
			m.ask = nil
			return yes()
		case "n", "N", "esc":
			m.ask = nil
		}
		return nil
	case m.form != nil:
		return m.formKey(msg)
	}
	m.notice = ""
	switch m.screen {
	case detailsScreen:
		return m.detailsKey(k)
	case projectsScreen:
		return m.projectsKey(k)
	case helpScreen:
		return m.helpKey(k)
	case searchScreen:
		return m.searchKey(msg)
	}
	return m.boardKey(k)
}

// quit ends the program once the daemon has every change. Asked again, it
// doesn't wait.
func (m *model) quit() tea.Cmd {
	if m.leaving || m.writes == 0 {
		return tea.Quit
	}
	m.leaving = true
	m.jobs = slices.DeleteFunc(m.jobs, isLoad)
	m.say("Saving…")
	return nil
}
