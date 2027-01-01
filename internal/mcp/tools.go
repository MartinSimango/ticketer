package mcp

import (
	"context"
	"errors"
	"fmt"

	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
)

const (
	defaultStatuses = "backlog, todo, in_progress, under_review or done unless the project's columns were changed; see list_columns"
	// defaultEventLimit is low because most events hold a whole ticket.
	defaultEventLimit = 20
	paging            = " Every description is included, which can be too much for a big project: " +
		"use summary to leave them out, and limit and offset to get a part."
)

var (
	types      = []string{string(api.Story), string(api.Task), string(api.Bug), string(api.Epic)}
	priorities = []string{string(api.Low), string(api.Medium), string(api.High), string(api.Urgent)}
	efforts    = []string{string(api.EffortNone), string(api.EffortLow), string(api.EffortMedium), string(api.EffortHigh)}
)

func ticketID(what string) param {
	return param{name: "id", kind: text, required: true, description: what + ", e.g. WEB-001"}
}

func projectRef(required bool, what string) param {
	return param{name: "project", kind: text, required: required, description: what + ": its key (WEB) or id (PROJ-1)"}
}

func status(required bool, what string) param {
	return param{name: "status", kind: text, required: required, description: what + ": " + defaultStatuses}
}

// listParams are the parameters that narrow down and cut a list of tickets.
var listParams = []param{
	projectRef(false, "Only this project's tickets"),
	status(false, "Only tickets in this column"),
	{name: "label", kind: text, description: "Only tickets with this label, in any case"},
	{name: "limit", kind: integer, description: "The most tickets to return, at least 1. If there are more, a second text says so. Default: all"},
	{name: "offset", kind: integer, description: "How many tickets to skip, to continue after an earlier limit. Default: 0"},
	{name: "summary", kind: boolean, description: "Leave out the descriptions. Default: false"},
}

// fieldParams are the fields of a ticket that create_ticket and update_ticket share.
var fieldParams = []param{
	{name: "description", kind: text, description: "The full text, in Markdown"},
	{name: "type", kind: text, enum: types, description: "One of " + oneOf(types)},
	{name: "priority", kind: text, enum: priorities, description: "One of " + oneOf(priorities)},
	{name: "effort", kind: text, enum: efforts, description: "How much work it is, which can decide the model that does it: one of " + oneOf(efforts)},
	{name: "source", kind: text, description: "Which of the project's sources it is about, by its slug; see list_sources. Not needed if there is one"},
	{name: "assignee", kind: text, description: "Who works on it, as free text"},
}

// tools are all the tools. The first ten are called by the hooks and commands
// of other repositories: keep their names, parameters and output.
//
// None may enable or reload a plugin, grant it permissions or run a script: an
// agent could widen its own access with it.
var tools = []tool{
	define(tool{
		name:        "list_projects",
		description: "List all projects with their keys. A project is a Kanban board; its key (e.g. WEB) starts its tickets' ids.",
		effect:      reads,
	}, func(ctx context.Context, svc Services, _ struct{}) (output, error) {
		out, err := svc.Projects.List(ctx)
		return output{data: convert(out, toProject)}, err
	}),

	define(tool{
		name: "create_project",
		description: "Create a new project. The key becomes the ticket prefix (e.g. WEB -> WEB-001). " +
			"It starts with the columns backlog, todo, in_progress, under_review and done.",
		effect: adds,
		params: []param{
			{name: "key", kind: text, required: true, description: "2-10 letters and digits, starting with a letter, e.g. WEB"},
			{name: "name", kind: text, required: true, description: "The name people see"},
		},
	}, func(ctx context.Context, svc Services, in api.ProjectCreate) (output, error) {
		return one(toProject)(svc.Projects.Create(ctx, in))
	}),

	define(tool{
		name:        "delete_project",
		description: "Delete a project and all of its tickets. This can't be undone.",
		effect:      destroys,
		params:      []param{{name: "id", kind: text, required: true, description: "The project's id (PROJ-1) or key (WEB)"}},
	}, func(ctx context.Context, svc Services, in idArg) (output, error) {
		return deleted(in.ID, svc.Projects.Delete(ctx, in.ID))
	}),

	define(tool{
		name:        "list_tickets",
		description: "List tickets, optionally filtered by project (key or id), status, and/or label." + paging,
		effect:      reads,
		params:      listParams,
	}, func(ctx context.Context, svc Services, in listArgs) (output, error) {
		return list(ctx, svc, in, "")
	}),

	define(tool{
		name:        "get_ticket",
		description: "Get a single ticket by its id (e.g. WEB-001), with its full description.",
		effect:      reads,
		params:      []param{ticketID("The ticket's id")},
	}, func(ctx context.Context, svc Services, in idArg) (output, error) {
		return one(toTicket)(svc.Tickets.Get(ctx, in.ID))
	}),

	define(tool{
		name: "search_tickets",
		description: "Find tickets that contain a text in their id, title, description, or labels, in any case. " +
			"Optionally scope to a project/status/label." + paging,
		effect: reads,
		params: append([]param{{name: "q", kind: text, required: true, description: "The text to find, taken literally"}}, listParams...),
	}, func(ctx context.Context, svc Services, in struct {
		listArgs
		Q string `json:"q"`
	}) (output, error) {
		return list(ctx, svc, in.listArgs, in.Q)
	}),

	define(tool{
		name:        "list_labels",
		description: "List all labels (with counts), most used first, optionally scoped to a project.",
		effect:      reads,
		params:      []param{projectRef(false, "Only this project's labels")},
	}, func(ctx context.Context, svc Services, in struct {
		Project string `json:"project"`
	}) (output, error) {
		out, err := svc.Tickets.Labels(ctx, in.Project)
		return output{data: convert(out, toLabel)}, err
	}),

	define(tool{
		name: "create_ticket",
		description: "Create a ticket at the end of a column. project and title are required. " +
			"Its id is chosen for it (e.g. WEB-001) and is in the result.",
		effect: adds,
		params: append([]param{
			projectRef(true, "The project it belongs to"),
			{name: "title", kind: text, required: true, description: "A short title"},
			status(false, "The column it goes in, by default backlog. Use todo only if the ticket is ready to be worked on: it says what has to be true when it is finished, and nothing is left to ask the user"),
			{name: "labels", kind: texts, description: "Labels, e.g. [\"backend\", \"bug\"]"},
		}, fieldParams...),
	}, func(ctx context.Context, svc Services, in api.TicketCreate) (output, error) {
		return one(toTicket)(svc.Tickets.Create(ctx, in))
	}),

	define(tool{
		name: "update_ticket",
		description: "Update fields on an existing ticket; the ones left out stay as they are. " +
			"Change status to move it to the end of another column (move_ticket can choose the place); set labels to replace the label list.",
		effect: changes,
		params: append([]param{
			ticketID("The ticket's id"),
			{name: "title", kind: text, description: "The new title; it can't be empty"},
			status(false, "The column to move it to"),
			{name: "labels", kind: texts, description: "The new labels, instead of all current ones"},
		}, fieldParams...),
	}, func(ctx context.Context, svc Services, in struct {
		idArg
		api.TicketUpdate
	}) (output, error) {
		return one(toTicket)(svc.Tickets.Update(ctx, in.ID, in.TicketUpdate))
	}),

	define(tool{
		name:        "delete_ticket",
		description: "Delete a ticket by its id. This can't be undone, and the id is never used again.",
		effect:      destroys,
		params:      []param{ticketID("The ticket's id")},
	}, func(ctx context.Context, svc Services, in idArg) (output, error) {
		return deleted(in.ID, svc.Tickets.Delete(ctx, in.ID))
	}),

	define(tool{
		name: "move_ticket",
		description: "Move a ticket to a place in a column, to change its status or its order in the column it is in. " +
			"Columns are ordered from the top, usually the most important ticket first.",
		effect: changes,
		params: []param{
			ticketID("The ticket's id"),
			status(true, "The column to put it in"),
			{name: "position", kind: integer, description: "Its place there, 0 for the top. Default: the end"},
		},
	}, func(ctx context.Context, svc Services, in struct {
		idArg
		api.TicketMove
	}) (output, error) {
		return one(toTicket)(svc.Tickets.Move(ctx, in.ID, in.TicketMove))
	}),

	define(tool{
		name: "list_columns",
		description: "List a project's columns in order. A column's slug is what a ticket's status is set to. " +
			"The ones with on_board false, by default the backlog, aren't shown on the board.",
		effect: reads,
		params: []param{projectRef(true, "The project")},
	}, func(ctx context.Context, svc Services, in projectArg) (output, error) {
		out, err := svc.Columns.List(ctx, in.Project)
		return output{data: convert(out, toColumn)}, err
	}),

	define(tool{
		name: "list_sources",
		description: "List where a project's code is: its sources, each a folder on this computer and maybe the address of its Git " +
			"repository. A ticket's source is the slug of one; if the project has only one, every ticket is about that. " +
			"found is false if the folder isn't there now. Only the user can change them.",
		effect: reads,
		params: []param{projectRef(true, "The project")},
	}, func(ctx context.Context, svc Services, in projectArg) (output, error) {
		out, err := svc.Sources.List(ctx, in.Project)
		return output{data: out}, err
	}),

	define(tool{
		name: "create_column",
		description: "Add a column at the end of a project's board. Its slug, the status of its tickets, " +
			"is made from the name: \"In QA\" becomes in_qa.",
		effect: adds,
		params: []param{
			projectRef(true, "The project"),
			{name: "name", kind: text, required: true, description: "The name people see"},
			{name: "on_board", kind: boolean, description: "Show it on the board. Default: true"},
		},
	}, func(ctx context.Context, svc Services, in struct {
		projectArg
		api.ColumnCreate
	}) (output, error) {
		return one(toColumn)(svc.Columns.Create(ctx, in.Project, in.ColumnCreate))
	}),

	define(tool{
		name:        "update_column",
		description: "Rename a column, or show or hide it on the board. Its slug, the status of its tickets, stays the same.",
		effect:      changes,
		params: []param{
			projectRef(true, "The project"),
			{name: "slug", kind: text, required: true, description: "The column's slug, e.g. in_progress; see list_columns"},
			{name: "name", kind: text, description: "The new name"},
			{name: "on_board", kind: boolean, description: "Whether to show it on the board"},
		},
	}, func(ctx context.Context, svc Services, in struct {
		projectArg
		api.ColumnUpdate
		Slug string `json:"slug"`
	}) (output, error) {
		return one(toColumn)(svc.Columns.Update(ctx, in.Project, in.Slug, in.ColumnUpdate))
	}),

	define(tool{
		name: "list_events",
		description: "List what changed on the boards, oldest first: every change to a ticket, project or column, with its data " +
			"and what it was before. Use it for a ticket's history (entity_id) or to see what is new since an event (after). " +
			"Old events are deleted after a while.",
		effect: reads,
		params: []param{
			{name: "after", kind: text, description: "Only events after the one with this id. Default: from the oldest"},
			{name: "type", kind: text, enum: eventTypes(), description: "Only this type of event"},
			projectRef(false, "Only this project's events, also after it was deleted"),
			{name: "entity_id", kind: text, description: "Only events of this ticket (WEB-001), project (PROJ-1) or column (its slug)"},
			{name: "limit", kind: integer, description: fmt.Sprintf("The most events to return, 1 to 500. Default: %d", defaultEventLimit)},
		},
	}, func(ctx context.Context, svc Services, in struct {
		After    string        `json:"after"`
		Type     api.EventType `json:"type"`
		Project  string        `json:"project"`
		EntityID string        `json:"entity_id"`
		Limit    *int          `json:"limit"`
	}) (output, error) {
		limit := defaultEventLimit
		if in.Limit != nil {
			limit = *in.Limit
		}
		found, err := svc.Events.List(ctx, service.EventFilter{
			After: in.After, Type: in.Type, Project: in.Project, EntityID: in.EntityID, Limit: &limit,
		})
		if err != nil {
			return output{}, err
		}
		out := output{data: convert(found, toEvent)}
		if len(found) == limit {
			out.note = fmt.Sprintf("There may be more. Call again with after %q for the next ones.", found[limit-1].Id)
		}
		return out, nil
	}),

	define(tool{
		name: "ask_questions",
		description: "Ask the user something about a ticket when they aren't there to answer: they answer later, in Ticketer. " +
			"Only ask what you can't find out yourself and what changes the result, and give a suggestion. " +
			"Ask all at once. Then don't guess and don't wait: end your work on what depends on it. list_questions has the answers later.",
		effect: adds,
		params: []param{
			ticketID("The ticket it is about"),
			{name: "questions", kind: asked, required: true, description: fmt.Sprintf("The questions. At most %d of a ticket can be open", service.MaxOpenQuestions)},
		},
	}, func(ctx context.Context, svc Services, in struct {
		idArg
		Questions []service.Question `json:"questions"`
	}) (output, error) {
		out, err := svc.Questions.Ask(ctx, in.ID, in.Questions)
		return output{data: convert(out, toQuestion)}, err
	}),

	define(tool{
		name: "list_questions",
		description: "List what was asked about a ticket, with the user's answers. An answer is empty until the user gave it. " +
			"Read this before you work on a ticket: the answers say what was decided.",
		effect: reads,
		params: []param{ticketID("The ticket")},
	}, func(ctx context.Context, svc Services, in idArg) (output, error) {
		out, err := svc.Questions.List(ctx, "", in.ID, true)
		if err != nil {
			return output{}, err
		}
		return output{data: convert(out.Questions, toQuestion)}, nil
	}),

	define(tool{
		name: "propose_spec",
		description: "Propose what to add to a ticket's description so that it is ready to be worked on. The user reads it, and approves it or says what is wrong; " +
			"only then it is added, below what the user wrote. It takes the place of a proposal that isn't approved yet.",
		effect: adds,
		params: []param{
			ticketID("The ticket it is for"),
			{name: "text", kind: text, required: true, description: "The spec, in Markdown: what to do and where, what has to be true when it is finished, and what was decided. It goes below the heading \"## Spec\", so its own headings start with ###"},
		},
	}, func(ctx context.Context, svc Services, in struct {
		idArg
		Text string `json:"text"`
	}) (output, error) {
		return one(toSpec)(svc.Questions.Propose(ctx, in.ID, in.Text))
	}),

	define(tool{
		name: "list_actions",
		description: "List the actions of the user's plugins: things to do with a ticket, such as github.create_branch. " +
			"run_action runs one. Only the user can add plugins.",
		effect: reads,
	}, func(_ context.Context, svc Services, _ struct{}) (output, error) {
		return output{data: convert(svc.Actions.List(), toAction)}, nil
	}),

	define(tool{
		name: "run_action",
		description: "Run an action of a plugin on a ticket, and wait for its result. It can change tickets and call other " +
			"programs, and what it did before a failure stays done.",
		effect: runs,
		params: []param{
			{name: "action", kind: text, required: true, description: "The action's name, e.g. github.create_branch; see list_actions"},
			ticketID("The ticket to run it on"),
			{name: "config", kind: object, description: "What the action needs to know besides the ticket, if anything. The plugin's author says what"},
		},
	}, func(ctx context.Context, svc Services, in struct {
		idArg
		Action string         `json:"action"`
		Config map[string]any `json:"config"`
	}) (output, error) {
		return one(toActionResult)(svc.Actions.Run(ctx, in.Action, api.ActionRun{Ticket: in.ID, Config: &in.Config}))
	}),
}

func eventTypes() []string {
	out := make([]string, len(events.Types))
	for i, t := range events.Types {
		out[i] = string(t)
	}
	return out
}

type idArg struct {
	ID string `json:"id"`
}

type projectArg struct {
	Project string `json:"project"`
}

type listArgs struct {
	Project string `json:"project"`
	Status  string `json:"status"`
	Label   string `json:"label"`
	Limit   *int   `json:"limit"`
	Offset  int    `json:"offset"`
	Summary bool   `json:"summary"`
}

// one turns a service's answer into an output.
func one[From, To any](f func(From) To) func(*From, error) (output, error) {
	return func(v *From, err error) (output, error) {
		if err != nil {
			return output{}, err
		}
		return output{data: f(*v)}, nil
	}
}

// deleted reports what a deletion did. Nothing to delete isn't an error.
func deleted(id string, err error) (output, error) {
	var svcErr *service.Error
	if errors.As(err, &svcErr) && svcErr.Code == service.CodeNotFound {
		return output{data: deletion{Deleted: false, ID: id}}, nil
	}
	return output{data: deletion{Deleted: true, ID: id}}, err
}

func list(ctx context.Context, svc Services, in listArgs, query string) (output, error) {
	if in.Limit != nil && *in.Limit == 0 {
		return output{}, service.NewValidationError(service.FieldError{Field: "limit", Message: "limit must be at least 1"})
	}
	if in.Status != "" {
		if err := svc.Columns.CheckStatus(ctx, in.Project, in.Status); err != nil {
			return output{}, err
		}
	}
	found, err := svc.Tickets.List(ctx, service.TicketFilter{
		Project: in.Project, Status: in.Status, Label: in.Label, Query: query,
	})
	if err != nil {
		return output{}, err
	}

	from := min(in.Offset, len(found))
	to := len(found)
	if in.Limit != nil {
		to = from + min(*in.Limit, len(found)-from)
	}
	out := output{data: convert(found[from:to], func(t api.Ticket) ticket {
		s := toTicket(t)
		if in.Summary {
			s.Description = nil
		}
		return s
	})}
	switch {
	case to < len(found):
		out.note = fmt.Sprintf("These are tickets %d to %d of %d. Call again with offset %d for the next ones.", from+1, to, len(found), to)
	case from == to && len(found) > 0:
		out.note = fmt.Sprintf("There are only %d tickets, so none after offset %d.", len(found), in.Offset)
	}
	return out, nil
}
