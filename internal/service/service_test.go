//go:build unit

// The services run against a real SQLite database in a temporary directory:
// it is quick, and most of their rules involve what the database does.
package service_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/storage"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

type fixture struct {
	*testing.T
	projects *service.ProjectService
	columns  *service.ColumnService
	tickets  *service.TicketService
	events   *service.EventService
}

// setup returns the services with one project, WEB.
func setup(t *testing.T) fixture {
	return fixtureOn(t, testsupport.NewStore(t))
}

func fixtureOn(t *testing.T, s *storage.Store) fixture {
	f := fixture{t, service.NewProjectService(s), service.NewColumnService(s), service.NewTicketService(s), service.NewEventService(s)}
	f.project("WEB")
	return f
}

func (f fixture) project(key string) *api.Project {
	f.Helper()
	p, err := f.projects.Create(f.Context(), api.ProjectCreate{Key: key, Name: key})
	require.NoError(f, err)
	return p
}

func (f fixture) ticket(title, status string, labels ...string) *api.Ticket {
	f.Helper()
	t, err := f.tickets.Create(f.Context(), api.TicketCreate{Project: "WEB", Title: title, Status: &status, Labels: &labels})
	require.NoError(f, err)
	return t
}

// column returns "title:position" for each ticket in a column, in order.
func (f fixture) column(status string) []string {
	f.Helper()
	ts, err := f.tickets.List(f.Context(), service.TicketFilter{Project: "WEB", Status: status})
	require.NoError(f, err)
	out := []string{}
	for _, t := range ts {
		out = append(out, fmt.Sprintf("%s:%d", t.Title, t.Position))
	}
	return out
}

func (f fixture) slugs() []string {
	f.Helper()
	cols, err := f.columns.List(f.Context(), "WEB")
	require.NoError(f, err)
	var out []string
	for _, c := range cols {
		out = append(out, c.Slug)
	}
	return out
}

func assertCode(t testing.TB, err error, code service.Code, fields ...string) {
	t.Helper()
	var e *service.Error
	require.ErrorAs(t, err, &e)
	assert.Equal(t, code, e.Code, err)
	var got []string
	for _, f := range e.Fields {
		got = append(got, f.Field)
	}
	assert.Equal(t, fields, got)
}

func p[T any](v T) *T { return &v }

func TestProjectService(t *testing.T) {
	ctx := t.Context()

	t.Run("create upper-cases the key and adds the default columns", func(t *testing.T) {
		f := setup(t)
		pr, err := f.projects.Create(ctx, api.ProjectCreate{Key: " api ", Name: " Backend "})
		require.NoError(t, err)
		assert.Equal(t, "API", pr.Key)
		assert.Equal(t, "Backend", pr.Name)
		assert.Equal(t, "PROJ-2", pr.Id)
		assert.Regexp(t, `^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$`, pr.CreatedAt)
		cols, err := f.columns.List(ctx, "API")
		require.NoError(t, err)
		assert.Equal(t, service.DefaultColumns, cols)
	})

	for _, key := range []string{"", "A", "1AB", "A-B", "ABCDEFGHIJK", "ÄB"} {
		t.Run("rejects key "+key, func(t *testing.T) {
			_, err := setup(t).projects.Create(ctx, api.ProjectCreate{Key: key, Name: "x"})
			assertCode(t, err, service.CodeValidationFailed, "key")
		})
	}

	t.Run("reports every invalid field", func(t *testing.T) {
		_, err := setup(t).projects.Create(ctx, api.ProjectCreate{})
		assertCode(t, err, service.CodeValidationFailed, "key", "name")
	})

	t.Run("a taken key is a conflict and uses up nothing", func(t *testing.T) {
		f := setup(t)
		_, err := f.projects.Create(ctx, api.ProjectCreate{Key: "web", Name: "x"})
		assertCode(t, err, service.CodeConflict)
		assert.Equal(t, "PROJ-2", f.project("API").Id)
	})

	t.Run("get by key in any case, or by id", func(t *testing.T) {
		f := setup(t)
		for _, ref := range []string{"WEB", "web", "PROJ-1"} {
			pr, err := f.projects.Get(ctx, ref)
			require.NoError(t, err)
			assert.Equal(t, "WEB", pr.Key)
		}
		_, err := f.projects.Get(ctx, "NOPE")
		assertCode(t, err, service.CodeNotFound)
	})

	t.Run("rename", func(t *testing.T) {
		f := setup(t)
		pr, err := f.projects.Update(ctx, "WEB", api.ProjectUpdate{Name: " Site "})
		require.NoError(t, err)
		assert.Equal(t, "Site", pr.Name)
		_, err = f.projects.Update(ctx, "WEB", api.ProjectUpdate{Name: " "})
		assertCode(t, err, service.CodeValidationFailed, "name")
		_, err = f.projects.Update(ctx, "NOPE", api.ProjectUpdate{Name: "x"})
		assertCode(t, err, service.CodeNotFound)
	})

	t.Run("delete removes its tickets only, and its id isn't reused", func(t *testing.T) {
		f := setup(t)
		f.project("API")
		f.ticket("a", "todo", "x")
		_, err := f.tickets.Create(ctx, api.TicketCreate{Project: "API", Title: "keep"})
		require.NoError(t, err)
		require.NoError(t, f.projects.Delete(ctx, "PROJ-1"))
		ts, err := f.tickets.List(ctx, service.TicketFilter{})
		require.NoError(t, err)
		require.Len(t, ts, 1)
		assert.Equal(t, "API-001", ts[0].Id)
		assertCode(t, f.projects.Delete(ctx, "WEB"), service.CodeNotFound)
		assert.Equal(t, "PROJ-3", f.project("WEB").Id)
	})
}

func TestColumnService(t *testing.T) {
	ctx := t.Context()

	t.Run("create at the end, with a slug from the name", func(t *testing.T) {
		f := setup(t)
		c, err := f.columns.Create(ctx, "WEB", api.ColumnCreate{Name: "  QA / In Review! "})
		require.NoError(t, err)
		assert.Equal(t, api.Column{Slug: "qa_in_review", Name: "QA / In Review!", Position: 5, OnBoard: true}, *c)
		assert.Equal(t, []string{"backlog", "todo", "in_progress", "under_review", "done", "qa_in_review"}, f.slugs())

		_, err = f.columns.Create(ctx, "WEB", api.ColumnCreate{Name: "qa in review"})
		assertCode(t, err, service.CodeConflict)
		_, err = f.columns.Create(ctx, "WEB", api.ColumnCreate{Name: " !! "})
		assertCode(t, err, service.CodeValidationFailed, "name")
		_, err = f.columns.Create(ctx, "NOPE", api.ColumnCreate{Name: "x"})
		assertCode(t, err, service.CodeNotFound)
	})

	t.Run("rename keeps the slug", func(t *testing.T) {
		f := setup(t)
		c, err := f.columns.Update(ctx, "WEB", "todo", api.ColumnUpdate{Name: p("Next up")})
		require.NoError(t, err)
		assert.Equal(t, api.Column{Slug: "todo", Name: "Next up", Position: 1, OnBoard: true}, *c)
		c, err = f.columns.Update(ctx, "WEB", "todo", api.ColumnUpdate{OnBoard: p(false)})
		require.NoError(t, err)
		assert.Equal(t, "Next up", c.Name)
		assert.False(t, c.OnBoard)

		_, err = f.columns.Update(ctx, "WEB", "todo", api.ColumnUpdate{Name: p(" ")})
		assertCode(t, err, service.CodeValidationFailed, "name")
		_, err = f.columns.Update(ctx, "WEB", "nope", api.ColumnUpdate{})
		assertCode(t, err, service.CodeNotFound)
	})

	t.Run("reorder", func(t *testing.T) {
		f := setup(t)
		order := []string{"done", "todo", "backlog", "in_progress", "under_review"}
		cols, err := f.columns.Reorder(ctx, "WEB", order)
		require.NoError(t, err)
		assert.Len(t, cols, 5)
		assert.Equal(t, order, f.slugs())
		for name, bad := range map[string][]string{
			"missing":  {"todo"},
			"repeated": {"todo", "todo", "backlog", "in_progress", "under_review"},
			"unknown":  {"done", "todo", "backlog", "in_progress", "nope"},
			"extra":    append([]string{"nope"}, order...),
			"empty":    nil,
		} {
			_, err := f.columns.Reorder(ctx, "WEB", bad)
			assertCode(t, err, service.CodeValidationFailed, "slugs")
			assert.Equal(t, order, f.slugs(), "%s changes nothing", name)
		}
	})

	t.Run("delete", func(t *testing.T) {
		f := setup(t)
		require.NoError(t, f.columns.Delete(ctx, "WEB", "under_review", ""), "an empty column needs no move_to")
		f.ticket("a", "todo")
		f.ticket("b", "todo")
		f.ticket("z", "done")

		assertCode(t, f.columns.Delete(ctx, "WEB", "todo", ""), service.CodeConflict)
		assertCode(t, f.columns.Delete(ctx, "WEB", "todo", "nope"), service.CodeValidationFailed, "move_to")
		assertCode(t, f.columns.Delete(ctx, "WEB", "todo", "todo"), service.CodeValidationFailed, "move_to")
		assertCode(t, f.columns.Delete(ctx, "WEB", "nope", ""), service.CodeNotFound)
		require.NoError(t, f.columns.Delete(ctx, "WEB", "todo", "done"))
		assert.Equal(t, []string{"z:0", "a:1", "b:2"}, f.column("done"))
		assert.Equal(t, []string{"backlog", "in_progress", "done"}, f.slugs())

		require.NoError(t, f.columns.Delete(ctx, "WEB", "backlog", ""))
		require.NoError(t, f.columns.Delete(ctx, "WEB", "in_progress", ""))
		assertCode(t, f.columns.Delete(ctx, "WEB", "done", ""), service.CodeConflict)
	})
}

func TestTicketService_Create(t *testing.T) {
	ctx := t.Context()

	t.Run("defaults", func(t *testing.T) {
		tk, err := setup(t).tickets.Create(ctx, api.TicketCreate{Project: "web", Title: "  Hello  "})
		require.NoError(t, err)
		assert.NotEmpty(t, tk.CreatedAt)
		assert.Equal(t, tk.CreatedAt, tk.UpdatedAt)
		tk.CreatedAt, tk.UpdatedAt = "", ""
		assert.Equal(t, api.Ticket{
			Id: "WEB-001", ProjectId: "PROJ-1", Title: "Hello", Type: api.Task, Status: "backlog",
			Priority: api.Medium, Effort: api.EffortNone, Labels: []string{}, Position: 0,
		}, *tk)
	})

	t.Run("without a backlog it goes in the first column", func(t *testing.T) {
		f := setup(t)
		require.NoError(t, f.columns.Delete(ctx, "WEB", "backlog", ""))
		tk, err := f.tickets.Create(ctx, api.TicketCreate{Project: "WEB", Title: "x"})
		require.NoError(t, err)
		assert.Equal(t, "todo", tk.Status)
	})

	t.Run("labels are trimmed, split at commas and deduplicated in any case", func(t *testing.T) {
		tk := setup(t).ticket("x", "todo", " Bug", "bug", "", "a,b", "ÉTÉ", "été")
		assert.Equal(t, []string{"Bug", "a", "b", "ÉTÉ"}, tk.Labels)
	})

	t.Run("validation", func(t *testing.T) {
		f := setup(t)
		_, err := f.tickets.Create(ctx, api.TicketCreate{Title: " ", Type: p(api.TicketType("x")), Priority: p(api.TicketPriority("x")), Effort: p(api.TicketEffort(""))})
		assertCode(t, err, service.CodeValidationFailed, "project", "title", "type", "priority", "effort")
		_, err = f.tickets.Create(ctx, api.TicketCreate{Project: "NOPE", Title: "x"})
		assertCode(t, err, service.CodeNotFound)
		_, err = f.tickets.Create(ctx, api.TicketCreate{Project: "WEB", Title: "x", Status: p("doing")})
		assertCode(t, err, service.CodeValidationFailed, "status")
		assert.ErrorContains(t, err, "backlog, todo, in_progress, under_review, done")
		assert.Equal(t, "WEB-001", f.ticket("x", "todo").Id, "failures use up no numbers")
	})

	t.Run("ids aren't reused after a delete", func(t *testing.T) {
		f := setup(t)
		f.ticket("a", "todo")
		require.NoError(t, f.tickets.Delete(ctx, f.ticket("b", "todo").Id))
		assert.Equal(t, "WEB-003", f.ticket("c", "todo").Id)
	})

	t.Run("50 at once get 50 ids", func(t *testing.T) {
		f := setup(t)
		var wg sync.WaitGroup
		var mu sync.Mutex
		ids := map[string]bool{}
		for range 50 {
			wg.Go(func() {
				tk, err := f.tickets.Create(ctx, api.TicketCreate{Project: "WEB", Title: "x"})
				if assert.NoError(t, err) {
					mu.Lock()
					defer mu.Unlock()
					ids[tk.Id] = true
				}
			})
		}
		wg.Wait()
		assert.Len(t, ids, 50)
	})
}

func TestTicketService_Update(t *testing.T) {
	ctx := t.Context()

	t.Run("changes only what is given", func(t *testing.T) {
		f := setup(t)
		before := f.ticket("a", "todo", "x", "y")
		after, err := f.tickets.Update(ctx, "web-001", api.TicketUpdate{Description: p("d"), Priority: p(api.Urgent), Effort: p(api.EffortHigh)})
		require.NoError(t, err)
		assert.GreaterOrEqual(t, after.UpdatedAt, before.UpdatedAt)
		want := *before
		want.Description, want.Priority, want.Effort, want.UpdatedAt = "d", api.Urgent, api.EffortHigh, after.UpdatedAt
		assert.Equal(t, want, *after)
		after, err = f.tickets.Update(ctx, "WEB-001", api.TicketUpdate{Effort: p(api.EffortNone)})
		require.NoError(t, err)
		assert.Equal(t, api.EffortNone, after.Effort, "it can be taken off")
	})

	t.Run("labels are replaced, and can be cleared", func(t *testing.T) {
		f := setup(t)
		f.ticket("a", "todo", "x", "y")
		tk, err := f.tickets.Update(ctx, "WEB-001", api.TicketUpdate{Labels: &[]string{"z", "x"}})
		require.NoError(t, err)
		assert.Equal(t, []string{"z", "x"}, tk.Labels)
		tk, err = f.tickets.Update(ctx, "WEB-001", api.TicketUpdate{Labels: &[]string{}})
		require.NoError(t, err)
		assert.Empty(t, tk.Labels)
	})

	t.Run("a new status appends; the same status stays put", func(t *testing.T) {
		f := setup(t)
		f.ticket("a", "todo")
		f.ticket("b", "todo")
		f.ticket("z", "done")
		_, err := f.tickets.Update(ctx, "WEB-001", api.TicketUpdate{Status: p("todo")})
		require.NoError(t, err)
		assert.Equal(t, []string{"a:0", "b:1"}, f.column("todo"))
		_, err = f.tickets.Update(ctx, "WEB-001", api.TicketUpdate{Status: p("done")})
		require.NoError(t, err)
		assert.Equal(t, []string{"b:0"}, f.column("todo"))
		assert.Equal(t, []string{"z:0", "a:1"}, f.column("done"))
	})

	t.Run("a failure changes nothing", func(t *testing.T) {
		f := setup(t)
		before := f.ticket("a", "todo")
		_, err := f.tickets.Update(ctx, "WEB-001", api.TicketUpdate{Title: p("new"), Labels: &[]string{"l"}, Status: p("nope")})
		assertCode(t, err, service.CodeValidationFailed, "status")
		_, err = f.tickets.Update(ctx, "WEB-001", api.TicketUpdate{Title: p(" ")})
		assertCode(t, err, service.CodeValidationFailed, "title")
		after, err := f.tickets.Get(ctx, "WEB-001")
		require.NoError(t, err)
		assert.Equal(t, before, after)
		_, err = f.tickets.Update(ctx, "WEB-009", api.TicketUpdate{})
		assertCode(t, err, service.CodeNotFound)
	})
}

func TestTicketService_Move(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		name       string
		id         string
		to         string
		position   *int
		todo, done []string
	}{
		{"up", "WEB-003", "todo", p(0), []string{"c:0", "a:1", "b:2"}, []string{"x:0", "y:1"}},
		{"down", "WEB-001", "todo", p(1), []string{"b:0", "a:1", "c:2"}, []string{"x:0", "y:1"}},
		{"nowhere", "WEB-002", "todo", p(1), []string{"a:0", "b:1", "c:2"}, []string{"x:0", "y:1"}},
		{"to the end", "WEB-001", "todo", nil, []string{"b:0", "c:1", "a:2"}, []string{"x:0", "y:1"}},
		{"past the end", "WEB-001", "todo", p(99), []string{"b:0", "c:1", "a:2"}, []string{"x:0", "y:1"}},
		{"into another column", "WEB-002", "done", p(1), []string{"a:0", "c:1"}, []string{"x:0", "b:1", "y:2"}},
		{"to another column's end", "WEB-002", "done", nil, []string{"a:0", "c:1"}, []string{"x:0", "y:1", "b:2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			for _, title := range []string{"a", "b", "c"} {
				f.ticket(title, "todo")
			}
			f.ticket("x", "done")
			f.ticket("y", "done")
			tk, err := f.tickets.Move(ctx, tc.id, api.TicketMove{Status: tc.to, Position: tc.position})
			require.NoError(t, err)
			assert.Equal(t, tc.to, tk.Status)
			assert.Equal(t, tc.todo, f.column("todo"))
			assert.Equal(t, tc.done, f.column("done"))
		})
	}

	t.Run("closes gaps a delete left", func(t *testing.T) {
		f := setup(t)
		for _, title := range []string{"a", "b", "c"} {
			f.ticket(title, "todo")
		}
		require.NoError(t, f.tickets.Delete(ctx, "WEB-002"))
		_, err := f.tickets.Move(ctx, "WEB-003", api.TicketMove{Status: "todo", Position: p(0)})
		require.NoError(t, err)
		assert.Equal(t, []string{"c:0", "a:1"}, f.column("todo"))
	})

	t.Run("errors", func(t *testing.T) {
		f := setup(t)
		f.ticket("a", "todo")
		_, err := f.tickets.Move(ctx, "WEB-001", api.TicketMove{Status: "nope"})
		assertCode(t, err, service.CodeValidationFailed, "status")
		_, err = f.tickets.Move(ctx, "WEB-001", api.TicketMove{Status: "todo", Position: p(-1)})
		assertCode(t, err, service.CodeValidationFailed, "position")
		_, err = f.tickets.Move(ctx, "WEB-009", api.TicketMove{Status: "todo"})
		assertCode(t, err, service.CodeNotFound)
	})
}

func TestTicketService_List(t *testing.T) {
	ctx := t.Context()
	f := setup(t)
	f.project("API")
	f.ticket("Fix the login", "todo", "Bug", "auth")
	f.ticket("100% done_ish", "done", "bug")
	f.ticket("Plain", "todo")
	_, err := f.tickets.Create(ctx, api.TicketCreate{Project: "API", Title: "Other", Description: p("mentions LOGIN"), Labels: &[]string{"auth"}})
	require.NoError(t, err)

	for _, tc := range []struct {
		name string
		f    service.TicketFilter
		want []string
	}{
		{"everything, by status", service.TicketFilter{}, []string{"API-001", "WEB-002", "WEB-001", "WEB-003"}},
		{"project", service.TicketFilter{Project: "api"}, []string{"API-001"}},
		{"status", service.TicketFilter{Status: "todo"}, []string{"WEB-001", "WEB-003"}},
		{"unknown status", service.TicketFilter{Status: "nope"}, []string{}},
		{"label in any case", service.TicketFilter{Label: "BUG"}, []string{"WEB-002", "WEB-001"}},
		{"label must match whole", service.TicketFilter{Label: "bu"}, []string{}},
		{"text in title or description", service.TicketFilter{Query: "login"}, []string{"API-001", "WEB-001"}},
		{"text in id", service.TicketFilter{Query: "web-00"}, []string{"WEB-002", "WEB-001", "WEB-003"}},
		{"text in a label", service.TicketFilter{Query: "AUT"}, []string{"API-001", "WEB-001"}},
		{"percent is literal", service.TicketFilter{Query: "0%"}, []string{"WEB-002"}},
		{"underscore is literal", service.TicketFilter{Query: "_"}, []string{"WEB-002"}},
		{"all together", service.TicketFilter{Project: "WEB", Status: "todo", Label: "auth", Query: "fix"}, []string{"WEB-001"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts, err := f.tickets.List(ctx, tc.f)
			require.NoError(t, err)
			got := []string{}
			for _, tk := range ts {
				got = append(got, tk.Id)
				one, err := f.tickets.Get(ctx, tk.Id)
				require.NoError(t, err)
				assert.Equal(t, *one, tk, "list and get agree")
			}
			assert.Equal(t, tc.want, got)
		})
	}

	_, err = f.tickets.List(ctx, service.TicketFilter{Project: "NOPE"})
	assertCode(t, err, service.CodeNotFound)

	t.Run("labels", func(t *testing.T) {
		got, err := f.tickets.Labels(ctx, "")
		require.NoError(t, err)
		assert.Equal(t, []api.LabelCount{{Label: "auth", Count: 2}, {Label: "Bug", Count: 1}, {Label: "bug", Count: 1}}, got)
		got, err = f.tickets.Labels(ctx, "API")
		require.NoError(t, err)
		assert.Equal(t, []api.LabelCount{{Label: "auth", Count: 1}}, got)
		_, err = f.tickets.Labels(ctx, "NOPE")
		assertCode(t, err, service.CodeNotFound)
	})
}
