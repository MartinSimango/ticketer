//go:build unit

package service_test

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	spec "github.com/MartinSimango/ticketer/api"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
)

// eventsOf returns the events that do causes.
func (f fixture) eventsOf(do func()) []api.Event {
	f.Helper()
	before := f.history("")
	do()
	return f.history(before[len(before)-1].Id)
}

func (f fixture) history(after string) []api.Event {
	f.Helper()
	es, err := f.events.List(f.Context(), service.EventFilter{After: after})
	require.NoError(f, err)
	return es
}

func types(es []api.Event) []api.EventType {
	out := []api.EventType{}
	for _, e := range es {
		out = append(out, e.Type)
	}
	return out
}

// data checks an event's type and entity, and that its data is exactly want.
func data(t testing.TB, e api.Event, typ api.EventType, entity string, want any) {
	t.Helper()
	assert.Equal(t, typ, e.Type)
	assert.Equal(t, entity, e.EntityId)
	assert.Equal(t, "WEB", *e.Project)
	assert.Equal(t, 1, e.Version)
	got, err := json.Marshal(e.Data)
	require.NoError(t, err)
	wanted, err := json.Marshal(want)
	require.NoError(t, err)
	assert.JSONEq(t, string(wanted), string(got))
}

func TestEvents_Tickets(t *testing.T) {
	ctx := t.Context()

	t.Run("created", func(t *testing.T) {
		f := setup(t)
		var tk *api.Ticket
		es := f.eventsOf(func() { tk = f.ticket("a <b>", "todo", "x") })
		require.Len(t, es, 1)
		data(t, es[0], api.TicketCreated, "WEB-001", map[string]any{"ticket": tk})
		assert.Equal(t, "2", es[0].Id)
		assert.Equal(t, "api", es[0].Origin)
		assert.Zero(t, es[0].Depth)
		assert.Regexp(t, `^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$`, es[0].Timestamp)
	})

	t.Run("updated lists only what changed, with old values", func(t *testing.T) {
		f := setup(t)
		f.ticket("a", "todo", "x")
		var tk *api.Ticket
		es := f.eventsOf(func() {
			var err error
			tk, err = f.tickets.Update(ctx, "WEB-001", api.TicketUpdate{
				Title: p("b"), Description: p("d"), Priority: p(api.Medium), Effort: p(api.EffortLow), Labels: &[]string{"y"}, Status: p("todo"),
			})
			require.NoError(t, err)
		})
		require.Len(t, es, 1)
		data(t, es[0], api.TicketUpdated, "WEB-001", map[string]any{
			"ticket": tk, "previous": map[string]any{"title": "a", "description": "", "effort": "none", "labels": []string{"x"}},
		})
	})

	t.Run("fields and status give updated, then moved", func(t *testing.T) {
		f := setup(t)
		f.ticket("z", "done")
		before := f.ticket("a", "todo")
		var after *api.Ticket
		es := f.eventsOf(func() {
			var err error
			after, err = f.tickets.Update(ctx, "WEB-002", api.TicketUpdate{Title: p("b"), Status: p("done")})
			require.NoError(t, err)
		})
		require.Len(t, es, 2)
		updated, err := es[0].Data.AsTicketUpdatedData()
		require.NoError(t, err)
		assert.Equal(t, api.TicketUpdated, es[0].Type)
		assert.Equal(t, "b", updated.Ticket.Title)
		assert.Equal(t, before.Status, updated.Ticket.Status, "not moved yet")
		data(t, es[1], api.TicketMoved, "WEB-002", map[string]any{
			"ticket": after, "from": "todo", "to": "done", "from_position": 0, "to_position": 1,
		})
	})

	t.Run("moved within a column", func(t *testing.T) {
		f := setup(t)
		for _, title := range []string{"a", "b", "c", "d"} {
			f.ticket(title, "todo")
		}
		require.NoError(t, f.tickets.Delete(ctx, "WEB-001")) // leaves b:1 c:2 d:3
		var tk *api.Ticket
		es := f.eventsOf(func() {
			var err error
			tk, err = f.tickets.Move(ctx, "WEB-003", api.TicketMove{Status: "todo"})
			require.NoError(t, err)
		})
		require.Len(t, es, 1)
		data(t, es[0], api.TicketMoved, "WEB-003", map[string]any{
			"ticket": tk, "from": "todo", "to": "todo", "from_position": 1, "to_position": 2,
		})
	})

	t.Run("deleted carries the last state", func(t *testing.T) {
		f := setup(t)
		tk := f.ticket("a", "todo", "x")
		es := f.eventsOf(func() { require.NoError(t, f.tickets.Delete(ctx, "web-001")) })
		require.Len(t, es, 1)
		data(t, es[0], api.TicketDeleted, "WEB-001", map[string]any{"ticket": tk})
	})
}

func TestEvents_ProjectsAndColumns(t *testing.T) {
	ctx := t.Context()

	t.Run("a project's life", func(t *testing.T) {
		f := setup(t)
		first := f.history("")
		require.Len(t, first, 1)
		pr, err := f.projects.Get(ctx, "WEB")
		require.NoError(t, err)
		data(t, first[0], api.ProjectCreated, "PROJ-1", map[string]any{"project": pr, "columns": service.DefaultColumns})

		f.ticket("a", "todo")
		es := f.eventsOf(func() {
			pr, err = f.projects.Update(ctx, "WEB", api.ProjectUpdate{Name: "Site"})
			require.NoError(t, err)
			require.NoError(t, f.projects.Delete(ctx, "WEB"))
		})
		require.Len(t, es, 2, "its tickets and columns get no events of their own")
		data(t, es[0], api.ProjectUpdated, "PROJ-1", map[string]any{"project": pr, "previous": map[string]any{"name": "WEB"}})
		data(t, es[1], api.ProjectDeleted, "PROJ-1", map[string]any{"project": pr})
	})

	t.Run("a column's life", func(t *testing.T) {
		f := setup(t)
		es := f.eventsOf(func() {
			_, err := f.columns.Create(ctx, "WEB", api.ColumnCreate{Name: "QA"})
			require.NoError(t, err)
			_, err = f.columns.Update(ctx, "WEB", "qa", api.ColumnUpdate{Name: p("QA"), OnBoard: p(false)})
			require.NoError(t, err)
			_, err = f.columns.Reorder(ctx, "WEB", []string{"qa", "backlog", "todo", "in_progress", "under_review", "done"})
			require.NoError(t, err)
			require.NoError(t, f.columns.Delete(ctx, "WEB", "qa", ""))
		})
		require.Len(t, es, 4)
		column := func(position int, onBoard bool) api.Column {
			return api.Column{Slug: "qa", Name: "QA", Position: position, OnBoard: onBoard}
		}
		data(t, es[0], api.ColumnCreated, "qa", map[string]any{"column": column(5, true)})
		data(t, es[1], api.ColumnUpdated, "qa", map[string]any{"column": column(5, false), "previous": map[string]any{"on_board": true}})
		reordered, err := es[2].Data.AsColumnsReorderedData()
		require.NoError(t, err)
		assert.Equal(t, api.ColumnReordered, es[2].Type)
		assert.Equal(t, "PROJ-1", es[2].EntityId)
		require.Len(t, reordered.Columns, 6)
		assert.Equal(t, column(0, false), reordered.Columns[0])
		data(t, es[3], api.ColumnDeleted, "qa", map[string]any{"column": column(0, false)})
	})

	t.Run("deleting a column moves its tickets first", func(t *testing.T) {
		f := setup(t)
		f.ticket("a", "todo")
		f.ticket("b", "todo")
		f.ticket("z", "done")
		es := f.eventsOf(func() { require.NoError(t, f.columns.Delete(ctx, "WEB", "todo", "done")) })
		assert.Equal(t, []api.EventType{api.TicketMoved, api.TicketMoved, api.ColumnDeleted}, types(es))
		for i, id := range []string{"WEB-001", "WEB-002"} {
			tk, err := f.tickets.Get(ctx, id)
			require.NoError(t, err)
			data(t, es[i], api.TicketMoved, id, map[string]any{
				"ticket": tk, "from": "todo", "to": "done", "from_position": i, "to_position": i + 1,
			})
		}
	})
}

func TestEvents_NothingChangedMeansNoEvent(t *testing.T) {
	ctx := t.Context()
	f := setup(t)
	f.ticket("a", "todo", "x")
	f.ticket("b", "todo")
	f.ticket("c", "todo")
	require.NoError(t, f.tickets.Delete(ctx, "WEB-001")) // a gap before b
	before, err := f.tickets.Get(ctx, "WEB-002")
	require.NoError(t, err)

	es := f.eventsOf(func() {
		for _, in := range []api.TicketUpdate{
			{}, {Title: p(" b ")}, {Labels: &[]string{" "}}, {Status: p("todo")},
			{Title: &before.Title, Description: &before.Description, Type: &before.Type, Priority: &before.Priority, Assignee: &before.Assignee},
		} {
			after, err := f.tickets.Update(ctx, "WEB-002", in)
			require.NoError(t, err)
			assert.Equal(t, before, after, "not even updated_at changes")
		}
		after, err := f.tickets.Move(ctx, "WEB-002", api.TicketMove{Status: "todo", Position: p(0)})
		require.NoError(t, err)
		assert.Equal(t, before, after)
		_, err = f.tickets.Move(ctx, "WEB-003", api.TicketMove{Status: "todo"})
		require.NoError(t, err)

		_, err = f.projects.Update(ctx, "WEB", api.ProjectUpdate{Name: "WEB"})
		require.NoError(t, err)
		_, err = f.columns.Update(ctx, "WEB", "todo", api.ColumnUpdate{Name: p("Todo"), OnBoard: p(true)})
		require.NoError(t, err)
		_, err = f.columns.Reorder(ctx, "WEB", f.slugs())
		require.NoError(t, err)
	})
	assert.Empty(t, es)
}

func TestEvents_AreAtomicWithTheChange(t *testing.T) {
	ctx := t.Context()

	t.Run("a rolled-back change leaves no event", func(t *testing.T) {
		f := setup(t)
		f.ticket("a", "todo")
		es := f.eventsOf(func() {
			// The title is changed and its event written before the status fails.
			_, err := f.tickets.Update(ctx, "WEB-001", api.TicketUpdate{Title: p("b"), Status: p("nope")})
			assertCode(t, err, service.CodeValidationFailed, "status")
		})
		assert.Empty(t, es)
		f.ticket("b", "todo")
		all := f.history("")
		assert.Equal(t, strconv.Itoa(len(all)), all[len(all)-1].Id, "ids have no gaps")
	})

	t.Run("without its event the change isn't made", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "ticketer.db")
		s, err := storage.Open(ctx, path)
		require.NoError(t, err)
		defer s.Close()
		f := fixtureOn(t, s)
		before := f.ticket("a", "todo")

		conn, err := sql.Open("sqlite", path)
		require.NoError(t, err)
		defer conn.Close()
		_, err = conn.Exec("CREATE TRIGGER no_events BEFORE INSERT ON events BEGIN SELECT RAISE(ABORT, 'full'); END")
		require.NoError(t, err)

		_, err = f.tickets.Move(ctx, "WEB-001", api.TicketMove{Status: "done"})
		require.ErrorContains(t, err, "full")
		_, err = f.tickets.Update(ctx, "WEB-001", api.TicketUpdate{Title: p("b")})
		require.ErrorContains(t, err, "full")
		require.ErrorContains(t, f.tickets.Delete(ctx, "WEB-001"), "full")
		after, err := f.tickets.Get(ctx, "WEB-001")
		require.NoError(t, err)
		assert.Equal(t, before, after)
	})
}

func TestEvents_Origin(t *testing.T) {
	f := setup(t)
	es := f.eventsOf(func() {
		ctx := events.WithOrigin(t.Context(), "plugin:triage", 2)
		_, err := f.tickets.Create(ctx, api.TicketCreate{Project: "WEB", Title: "x"})
		require.NoError(t, err)
	})
	require.Len(t, es, 1)
	assert.Equal(t, "plugin:triage", es[0].Origin)
	assert.Equal(t, 2, es[0].Depth)
}

func TestEventService_List(t *testing.T) {
	ctx := t.Context()
	f := setup(t)
	f.ticket("a", "todo")
	f.project("API")
	f.ticket("b", "todo")
	_, err := f.tickets.Move(ctx, "WEB-001", api.TicketMove{Status: "done"})
	require.NoError(t, err)
	require.NoError(t, f.projects.Delete(ctx, "API"))

	for _, tc := range []struct {
		name string
		f    service.EventFilter
		want []string
	}{
		{"everything", service.EventFilter{}, []string{"1", "2", "3", "4", "5", "6"}},
		{"after", service.EventFilter{After: "4"}, []string{"5", "6"}},
		{"after the last", service.EventFilter{After: "6"}, []string{}},
		{"limit", service.EventFilter{After: "1", Limit: p(2)}, []string{"2", "3"}},
		{"type", service.EventFilter{Type: api.TicketCreated}, []string{"2", "4"}},
		{"project by key", service.EventFilter{Project: "web"}, []string{"1", "2", "4", "5"}},
		{"project by id", service.EventFilter{Project: "PROJ-1"}, []string{"1", "2", "4", "5"}},
		{"deleted project", service.EventFilter{Project: "api"}, []string{"3", "6"}},
		{"unknown project", service.EventFilter{Project: "NOPE"}, []string{}},
		{"entity in any case", service.EventFilter{EntityID: "web-001"}, []string{"2", "5"}},
		{"all together", service.EventFilter{After: "2", Type: api.TicketMoved, Project: "WEB", EntityID: "WEB-001"}, []string{"5"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es, err := f.events.List(ctx, tc.f)
			require.NoError(t, err)
			got := []string{}
			for _, e := range es {
				got = append(got, e.Id)
			}
			assert.Equal(t, tc.want, got)
		})
	}

	for field, bad := range map[string]service.EventFilter{
		"after": {After: "-1"}, "type": {Type: "ticket.exploded"}, "limit": {Limit: p(0)},
	} {
		_, err := f.events.List(ctx, bad)
		assertCode(t, err, service.CodeValidationFailed, field)
	}

	t.Run("100 by default", func(t *testing.T) {
		for range 100 {
			f.ticket("x", "todo")
		}
		assert.Len(t, f.history(""), 100)
	})
}

func TestEventTypesMatchTheSpec(t *testing.T) {
	var doc struct {
		Components struct {
			Schemas struct {
				EventType struct{ Enum []api.EventType } `yaml:"EventType"`
			}
		}
	}
	require.NoError(t, yaml.Unmarshal(spec.Spec, &doc))
	assert.ElementsMatch(t, doc.Components.Schemas.EventType.Enum, events.Types)
}
