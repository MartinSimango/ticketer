package tui

import (
	"cmp"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

type field int

const (
	titleField field = iota
	descriptionField
	typeField
	statusField
	priorityField
	effortField
	assigneeField
	labelsField
	sourceField // only shows if there is something to choose
	fieldCount
)

var (
	fieldNames = [fieldCount]string{"Title", "Description", "Type", "Status", "Priority", "Effort", "Assignee", "Labels", "Source"}
	types      = []api.TicketType{api.Story, api.Task, api.Bug, api.Epic}
	priorities = []api.TicketPriority{api.Low, api.Medium, api.High, api.Urgent}
	efforts    = []api.TicketEffort{api.EffortNone, api.EffortLow, api.EffortMedium, api.EffortHigh}
)

// maxLines is how many lines the text area can hold. It drops the rest.
const maxLines = 10000

// minDescription is how many lines it gets, if there is space.
const minDescription = 4

// newlines makes the text area take each line ending for one line, not two.
var newlines = strings.NewReplacer("\r\n", "\n")

// form edits a ticket, or makes a new one.
type form struct {
	project string
	base    *api.Ticket // the ticket as it was, or nil for a new one

	inputs      map[field]*textinput.Model // the fields of one line
	description textarea.Model
	partial     bool // the text area has only the start, to look at
	kind        api.TicketType
	status      string // slug of the column
	priority    api.TicketPriority
	effort      api.TicketEffort
	source      string // slug, or empty
	count       field  // how many of the fields show

	// The text and options before any typing. The inputs drop some
	// characters, so this can differ from the ticket.
	start  [fieldCount]string
	focus  field
	first  int // first line on the screen
	saving bool
	err    string // why saving failed
	note   string // what happened to the ticket in the meantime
}

func (m *model) newTicket() tea.Cmd {
	t := api.Ticket{Type: api.Task, Priority: api.Medium, Effort: api.EffortNone, Status: m.cursor().column}
	if t.Status == "" {
		t.Status = m.columns[0].Slug
	}
	return m.openForm(t, nil)
}

func (m *model) editTicket(t api.Ticket) tea.Cmd {
	t.Status, _ = m.find(t.Id)
	return m.openForm(t, &t)
}

func (m *model) openForm(t api.Ticket, base *api.Ticket) tea.Cmd {
	f := &form{
		project: m.project.Key, base: base,
		inputs: map[field]*textinput.Model{}, description: textarea.New(),
		kind: t.Type, status: t.Status, priority: t.Priority, effort: t.Effort, source: t.Source, count: sourceField,
	}
	if len(m.sources) > 1 || t.Source != "" {
		f.count = fieldCount
	}
	for name, text := range map[field]string{
		titleField: t.Title, assigneeField: t.Assignee, labelsField: strings.Join(t.Labels, ", "),
	} {
		in := newInput(text)
		f.inputs[name] = &in
	}
	d := &f.description
	d.Prompt, d.ShowLineNumbers, d.MaxHeight, d.MaxWidth = "", false, 0, 0
	d.SetStyles(textarea.Styles{Cursor: textarea.CursorStyle{Blink: true}})
	d.SetVirtualCursor(false)
	text := newlines.Replace(t.Description)
	if lines := strings.SplitN(text, "\n", maxLines+1); len(lines) > maxLines {
		f.partial = true
		text = strings.Join(lines[:100], "\n") + "\n…"
	}
	d.SetValue(text)
	d.MoveToBegin()
	for i := range fieldCount {
		f.start[i] = f.value(i)
	}
	m.form = f
	return f.focusOn(titleField)
}

// newInput is a text of one line, without colours or a prompt.
func newInput(text string) textinput.Model {
	in := textinput.New()
	in.Prompt = ""
	in.SetStyles(textinput.Styles{Cursor: textinput.CursorStyle{Blink: true}})
	in.SetVirtualCursor(false)
	in.SetValue(text)
	return in
}

// value is what a field has now.
func (f *form) value(i field) string {
	switch i {
	case descriptionField:
		return f.description.Value()
	case typeField:
		return string(f.kind)
	case statusField:
		return f.status
	case priorityField:
		return string(f.priority)
	case effortField:
		return string(f.effort)
	case sourceField:
		return f.source
	}
	return f.inputs[i].Value()
}

func (f *form) changed(i field) bool { return f.value(i) != f.start[i] }

func (f *form) dirty() bool {
	for i := range fieldCount {
		if f.changed(i) {
			return true
		}
	}
	return false
}

// refresh compares the ticket with the daemon's, without touching the form.
func (f *form) refresh(tickets []api.Ticket) {
	if f.base == nil || f.saving {
		return
	}
	i := slices.IndexFunc(tickets, func(t api.Ticket) bool { return t.Id == f.base.Id })
	switch {
	case i < 0:
		f.note = f.base.Id + " was deleted in the meantime. It can't be saved"
	case tickets[i].UpdatedAt != f.base.UpdatedAt:
		f.note = f.base.Id + " was changed in the meantime. Saving only changes the fields you changed"
	}
}

func (f *form) focusOn(i field) tea.Cmd {
	f.focus = (i + f.count) % f.count
	f.description.Blur()
	for _, in := range f.inputs {
		in.Blur()
	}
	if f.focus == descriptionField {
		return f.description.Focus()
	}
	if in := f.inputs[f.focus]; in != nil {
		return in.Focus()
	}
	return nil
}

// update passes a message to the focused text.
func (f *form) update(msg tea.Msg) (cmd tea.Cmd) {
	if f.saving {
		return nil // it would be lost
	}
	if paste, ok := msg.(tea.PasteMsg); ok {
		paste.Content = newlines.Replace(paste.Content)
		msg = paste
	}
	if f.focus == descriptionField {
		if f.partial {
			f.err = "The description is too long to edit here"
			return nil
		}
		f.description, cmd = f.description.Update(msg)
	} else if in := f.inputs[f.focus]; in != nil {
		*in, cmd = in.Update(msg)
	}
	return cmd
}

func (m *model) formKey(msg tea.KeyPressMsg) tea.Cmd {
	f := m.form
	if f.saving {
		return nil
	}
	d := &f.description
	onDescription := f.focus == descriptionField
	switch k := msg.String(); k {
	case "esc":
		if f.dirty() {
			m.ask = &question{"Discard your changes? (y/n)", func() tea.Cmd { m.form = nil; return nil }}
		} else {
			m.form = nil
		}
		return nil
	case "ctrl+s":
		return m.save()
	case "tab":
		return f.focusOn(f.focus + 1)
	case "shift+tab":
		return f.focusOn(f.focus - 1)
	case "up":
		if !onDescription || d.Line() == 0 && d.LineInfo().RowOffset == 0 {
			return f.focusOn(f.focus - 1)
		}
	case "down":
		if !onDescription || d.Line() == d.LineCount()-1 && d.LineInfo().RowOffset+1 >= d.LineInfo().Height {
			return f.focusOn(f.focus + 1)
		}
	case "enter":
		if f.focus == f.count-1 {
			return m.save()
		}
		if !onDescription {
			return f.focusOn(f.focus + 1)
		}
	case "left", "right":
		by := 1
		if k == "left" {
			by = -1
		}
		switch f.focus {
		case typeField:
			f.kind = cycle(types, f.kind, by)
			return nil
		case statusField:
			slugs := make([]string, len(m.columns))
			for i, c := range m.columns {
				slugs[i] = c.Slug
			}
			f.status = cycle(slugs, f.status, by)
			return nil
		case priorityField:
			f.priority = cycle(priorities, f.priority, by)
			return nil
		case effortField:
			f.effort = cycle(efforts, f.effort, by)
			return nil
		case sourceField:
			slugs := []string{""}
			for _, s := range m.sources {
				slugs = append(slugs, s.Slug)
			}
			f.source = cycle(slugs, f.source, by)
			return nil
		}
	}
	return f.update(msg)
}

// cycle returns the option after or before the current one, and starts over at
// the end.
func cycle[T comparable](options []T, current T, by int) T {
	i := slices.Index(options, current)
	if i < 0 {
		return options[0] // the current one was deleted
	}
	return options[(i+by+len(options))%len(options)]
}

// save sends the form. It stays open until the daemon has the ticket.
func (m *model) save() tea.Cmd {
	f := m.form
	f.err = ""
	if strings.TrimSpace(f.value(titleField)) == "" {
		f.err = "Title is required"
		return f.focusOn(titleField)
	}
	if f.base != nil && !f.dirty() {
		m.form = nil
		m.say("Nothing changed")
		return nil
	}
	f.saving = true
	title, description, assignee := f.value(titleField), f.value(descriptionField), f.value(assigneeField)
	labels := strings.Split(f.value(labelsField), ",") // the API tidies them
	kind, status, priority, effort, source := f.kind, f.status, f.priority, f.effort, f.source
	ctx, c := m.ctx, m.api

	if f.base == nil {
		in := api.TicketCreate{
			Project: f.project, Title: title, Description: &description, Type: &kind, Status: &status,
			Priority: &priority, Effort: &effort, Assignee: &assignee, Labels: &labels,
		}
		if f.count > sourceField {
			in.Source = &source
		}
		return m.write(func() tea.Msg {
			t, err := c.CreateTicket(ctx, in)
			return saved{t, err}
		})
	}
	// Only the changed fields, so as not to undo what others did.
	var in api.TicketUpdate
	for i, set := range map[field]func(){
		titleField:       func() { in.Title = &title },
		descriptionField: func() { in.Description = &description },
		typeField:        func() { in.Type = &kind },
		statusField:      func() { in.Status = &status },
		priorityField:    func() { in.Priority = &priority },
		effortField:      func() { in.Effort = &effort },
		assigneeField:    func() { in.Assignee = &assignee },
		labelsField:      func() { in.Labels = &labels },
		sourceField:      func() { in.Source = &source },
	} {
		if f.changed(i) {
			set()
		}
	}
	id := f.base.Id
	return m.write(func() tea.Msg {
		t, err := c.UpdateTicket(ctx, id, in)
		return saved{t, err}
	})
}

// nameWidth is the space before the fields: less if there is little.
func nameWidth(width int) int {
	if width < 40 {
		return 8
	}
	return 14
}

// layoutForm fits the inputs to the screen, and scrolls to the focused one.
func (m *model) layoutForm() {
	f := m.form
	width, height := m.room()
	width = max(1, width-nameWidth(width)-1)
	for _, in := range f.inputs {
		in.SetWidth(max(1, width-1)) // the cursor can be after the text
		in.SetCursor(in.Position())  // scrolls the text to it
	}
	f.description.SetWidth(width)
	_ = f.description.View() // SetHeight scrolls in the text as it was last drawn
	lines := len(m.wrap(f.description.Value(), width)) + 1
	f.description.SetHeight(max(1, min(max(lines, minDescription), height-int(f.count))))
	at := 1 + int(f.focus)
	switch {
	case f.focus > descriptionField:
		at += f.description.Height() - 1
	case f.focus == descriptionField:
		if c := f.description.Cursor(); c != nil {
			at += c.Y
		}
	}
	f.first = scrollTo(f.first, at, height, int(f.count)+f.description.Height())
}

// formLines draws the form, and says where the cursor is.
func (m *model) formLines(width, height int) ([]string, *tea.Cursor) {
	f := m.form
	names := nameWidth(width)
	width = max(1, width-names-1)
	lines := []string{""}
	var cursor *tea.Cursor
	for i := range f.count {
		name, style := span{"  " + fieldNames[i], m.style.muted}, m.style.plain
		if i == f.focus {
			name, style = span{"› " + fieldNames[i], m.style.accent}, m.style.bold
		}
		var values []string
		focused := i == f.focus && !f.saving
		switch i {
		case descriptionField:
			values = strings.Split(f.description.View(), "\n")
			if focused {
				cursor = f.description.Cursor()
			}
		case typeField:
			values = []string{"‹ " + string(f.kind) + " ›"}
		case statusField:
			values = []string{"‹ " + m.column(f.status).Name + " ›"}
		case priorityField:
			values = []string{"‹ " + string(f.priority) + " ›"}
		case effortField:
			values = []string{"‹ " + string(f.effort) + " ›"}
		case sourceField:
			values = []string{"‹ " + cmp.Or(m.source(f.source), "none") + " ›"}
		default:
			values = []string{f.value(i)}
			if focused {
				values, cursor = []string{f.inputs[i].View()}, f.inputs[i].Cursor()
			} else if values[0] == "" {
				values = []string{"—"}
			}
		}
		if focused && cursor != nil {
			cursor.X += names
			cursor.Y += len(lines) - f.first
		}
		if !slices.Contains([]field{typeField, statusField, priorityField, effortField, sourceField}, i) {
			style = m.style.plain
		}
		for y, value := range values {
			if y > 0 {
				name.text = ""
			}
			lines = append(lines, m.line(names-1, name)+" "+m.line(width, span{strings.TrimRight(value, " "), style}))
		}
	}
	return lines[f.first:min(len(lines), f.first+height)], cursor
}
