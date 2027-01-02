package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/storage"
)

const (
	// MaxOpenQuestions is how many questions about a ticket can wait.
	MaxOpenQuestions = 5

	maxQuestion = 2000
	maxChoices  = 6
	maxChoice   = 300
	maxAnswer   = 10_000
	maxSpec     = 100_000
)

// rejectedSpec is the question that the user answers by rejecting a spec.
const rejectedSpec = "What should be different in the spec that was proposed?"

// QuestionService keeps what agents wait for: answers to their questions, and
// approval of the specs they propose.
//
// Agents may ask and propose. Only a person may answer, approve and reject, so
// MCP must never have those.
type QuestionService struct {
	store *storage.Store
}

// NewQuestionService builds a QuestionService.
func NewQuestionService(store *storage.Store) *QuestionService { return &QuestionService{store: store} }

// Question is one that an agent asks.
type Question struct {
	Question string `json:"question"`
	// Choices are answers to choose from, if any. Others are always possible.
	Choices []string `json:"choices"`
	// Suggestion is what the agent would pick, or "".
	Suggestion string `json:"suggestion"`
}

// List returns what waits for the user, oldest first. project is a key or id,
// and ticket an id; "" is for all. With all it has the answered questions too.
func (s *QuestionService) List(ctx context.Context, project, ticket string, all bool) (*api.Waiting, error) {
	var out *api.Waiting
	err := s.store.ReadTx(ctx, func(q *storage.Queries) error {
		projectID, err := optionalProject(ctx, q, project)
		if err != nil {
			return err
		}
		if ticket != "" {
			_, t, err := getTicket(ctx, q, ticket)
			if err != nil {
				return err
			}
			ticket = t.Id
		}
		out, err = waiting(ctx, q, projectID, optional(ticket), all)
		return err
	})
	return out, err
}

func waiting(ctx context.Context, q *storage.Queries, projectID, ticketID any, all bool) (*api.Waiting, error) {
	out := &api.Waiting{Questions: []api.Question{}, Specs: []api.Spec{}}
	var answeredToo any // nil is for no
	if all {
		answeredToo = 1
	}
	rows, err := q.ListQuestions(ctx, db.ListQuestionsParams{ProjectID: projectID, TicketID: ticketID, AnsweredToo: answeredToo})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		question, err := toQuestion(r.Question, r.Title)
		if err != nil {
			return nil, err
		}
		out.Questions = append(out.Questions, question)
	}
	specs, err := q.ListProposedSpecs(ctx, db.ListProposedSpecsParams{ProjectID: projectID, TicketID: ticketID})
	if err != nil {
		return nil, err
	}
	used, err := ticketTokens(ctx, q, projectID, ticketID, string(api.AgentRefine))
	for _, r := range specs {
		out.Specs = append(out.Specs, toSpec(r.Spec, r.Title, used(r.Spec.TicketID)))
	}
	return out, err
}

// Ask adds questions about a ticket, all or none, and returns them.
func (s *QuestionService) Ask(ctx context.Context, ticket string, in []Question) ([]api.Question, error) {
	if len(in) == 0 {
		return nil, NewValidationError(FieldError{"questions", "questions can't be empty"})
	}
	var invalid []FieldError
	for i := range in {
		invalid = append(invalid, in[i].tidy(i+1)...)
	}
	if len(invalid) > 0 {
		return nil, NewValidationError(invalid[0], invalid[1:]...)
	}
	var out []api.Question
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		p, t, err := ticketAndProject(ctx, q, ticket)
		if err != nil {
			return err
		}
		open, err := q.CountOpenQuestions(ctx, t.Id)
		if err != nil {
			return err
		}
		if int(open)+len(in) > MaxOpenQuestions {
			return NewError(CodeConflict, fmt.Sprintf("%s already has %d open questions, and %d is the most. Ask only what you can't find out or decide yourself", t.Id, open, MaxOpenQuestions), nil)
		}
		for _, question := range in {
			choices, err := json.Marshal(question.Choices)
			if err != nil {
				return err
			}
			row, err := q.CreateQuestion(ctx, db.CreateQuestionParams{
				TicketID: t.Id, AskedBy: events.Origin(ctx), Question: question.Question, Choices: string(choices), Suggestion: question.Suggestion, AskedAt: storage.Now(),
			})
			if err != nil {
				return err
			}
			added, err := toQuestion(row, t.Title)
			if err != nil {
				return err
			}
			out = append(out, added)
		}
		return events.Record(ctx, q, api.QuestionsAsked, p.Key, t.Id, api.QuestionEventData{Ticket: t.Id, AskedBy: events.Origin(ctx)})
	})
	return out, err
}

// tidy trims the texts and finds what is wrong with question n.
func (q *Question) tidy(n int) (invalid []FieldError) {
	wrong := func(format string, args ...any) {
		invalid = append(invalid, FieldError{"questions", fmt.Sprintf("question %d: ", n) + fmt.Sprintf(format, args...)})
	}
	q.Question, q.Suggestion = strings.TrimSpace(q.Question), strings.TrimSpace(q.Suggestion)
	if q.Question == "" {
		wrong("question is required")
	}
	if utf8.RuneCountInString(q.Question) > maxQuestion {
		wrong("question can have up to %d characters", maxQuestion)
	}
	if utf8.RuneCountInString(q.Suggestion) > maxQuestion {
		wrong("suggestion can have up to %d characters", maxQuestion)
	}
	choices := []string{}
	for _, c := range q.Choices {
		switch c = strings.TrimSpace(c); {
		case c == "":
			wrong("a choice can't be empty")
		case utf8.RuneCountInString(c) > maxChoice:
			wrong("a choice can have up to %d characters", maxChoice)
		case !slices.Contains(choices, c):
			choices = append(choices, c)
		}
	}
	if q.Choices = choices; len(choices) > maxChoices {
		wrong("there can be up to %d choices", maxChoices)
	}
	return invalid
}

// Answer saves the user's answers, all or none. Once no question is open, the
// agent can go on, which the event says.
func (s *QuestionService) Answer(ctx context.Context, ticket string, in []api.Answer) (*api.Waiting, error) {
	if len(in) == 0 {
		return nil, NewValidationError(FieldError{"answers", "answers can't be empty"})
	}
	return s.change(ctx, ticket, func(q *storage.Queries, p db.Project, t *api.Ticket) error {
		for _, a := range in {
			text, err := answerText("answers", a.Answer)
			if err != nil {
				return err
			}
			id, _ := strconv.ParseInt(a.Question, 10, 64) // 0 is nobody's
			rows, err := q.AnswerQuestion(ctx, db.AnswerQuestionParams{ID: id, TicketID: t.Id, Answer: text, AnsweredAt: storage.Now()})
			if err != nil {
				return err
			}
			if rows == 0 {
				return NewError(CodeConflict, fmt.Sprintf("%s has no open question %q; it may be answered already", t.Id, a.Question), nil)
			}
		}
		return answered(ctx, q, p, t.Id)
	})
}

// answered records that the agent can go on, if no question is open.
func answered(ctx context.Context, q *storage.Queries, p db.Project, ticket string) error {
	open, err := q.CountOpenQuestions(ctx, ticket)
	if err != nil || open > 0 {
		return err
	}
	rows, err := q.ListQuestions(ctx, db.ListQuestionsParams{TicketID: ticket, AnsweredToo: 1})
	if err != nil {
		return err
	}
	return events.Record(ctx, q, api.QuestionsAnswered, p.Key, ticket, api.QuestionEventData{Ticket: ticket, AskedBy: rows[len(rows)-1].Question.AskedBy})
}

func answerText(field, text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", NewValidationError(FieldError{field, "an answer can't be empty"})
	}
	if utf8.RuneCountInString(text) > maxAnswer {
		return "", NewValidationError(FieldError{field, fmt.Sprintf("an answer can have up to %d characters", maxAnswer)})
	}
	return text, nil
}

// Propose suggests what to add to a ticket's description. It takes the place of
// what was proposed before and not approved yet.
func (s *QuestionService) Propose(ctx context.Context, ticket, text string) (*api.Spec, error) {
	text, err := specText(text)
	if err != nil {
		return nil, err
	}
	var out api.Spec
	err = s.store.Tx(ctx, func(q *storage.Queries) error {
		p, t, err := ticketAndProject(ctx, q, ticket)
		if err != nil {
			return err
		}
		before, err := q.GetProposedSpec(ctx, t.Id)
		if err == nil {
			err = q.SetSpecStatus(ctx, db.SetSpecStatusParams{ID: before.ID, Status: "replaced"})
		} else if storage.IsNotFound(err) {
			err = nil
		}
		if err != nil {
			return err
		}
		row, err := q.CreateSpec(ctx, db.CreateSpecParams{TicketID: t.Id, ProposedBy: events.Origin(ctx), Text: text, ProposedAt: storage.Now()})
		if err != nil {
			return err
		}
		used, err := ticketTokens(ctx, q, nil, t.Id, string(api.AgentRefine))
		if err != nil {
			return err
		}
		out = toSpec(row, t.Title, used(t.Id))
		return events.Record(ctx, q, api.SpecProposed, p.Key, t.Id, api.QuestionEventData{Ticket: t.Id, AskedBy: row.ProposedBy})
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func specText(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", NewValidationError(FieldError{"text", "text can't be empty"})
	}
	if utf8.RuneCountInString(text) > maxSpec {
		return "", NewValidationError(FieldError{"text", fmt.Sprintf("text can have up to %d characters", maxSpec)})
	}
	return text, nil
}

// Approve adds the proposed spec to the ticket's description, below what is
// there, and moves the ticket to the column todo if it isn't that far yet.
func (s *QuestionService) Approve(ctx context.Context, ticket string, in api.SpecApprove) (*api.Ticket, error) {
	var out *api.Ticket
	_, err := s.change(ctx, ticket, func(q *storage.Queries, p db.Project, t *api.Ticket) error {
		spec, err := proposed(ctx, q, t.Id, in.Spec)
		if err != nil {
			return err
		}
		text := spec.Text
		if in.Text != nil {
			if text, err = specText(*in.Text); err != nil {
				return err
			}
		}
		if before := strings.TrimRight(t.Description, "\n "); before != "" {
			text = before + "\n\n## Spec\n\n" + text
		}
		if err := q.SetSpecStatus(ctx, db.SetSpecStatusParams{ID: spec.ID, Status: "approved"}); err != nil {
			return err
		}
		row, before, err := getTicket(ctx, q, t.Id)
		if err != nil {
			return err
		}
		if out, err = updateFields(ctx, q, p.Key, row.Ticket, before, api.TicketUpdate{Description: &text}); err != nil {
			return err
		}
		columns, err := q.ListColumns(ctx, p.ID)
		if err != nil {
			return err
		}
		place := func(slug string) int {
			return slices.IndexFunc(columns, func(c db.Column) bool { return c.Slug == slug })
		}
		if place(before.Status) < place("todo") { // never true without that column
			if out, err = moveTicket(ctx, q, p.Key, row, out, "todo", -1); err != nil {
				return err
			}
		}
		return events.Record(ctx, q, api.SpecApproved, p.Key, t.Id, api.QuestionEventData{Ticket: t.Id, AskedBy: spec.ProposedBy})
	})
	return out, err
}

// Reject takes the proposed spec back. What is wrong with it is for the agent,
// which finds it among the answers.
func (s *QuestionService) Reject(ctx context.Context, ticket string, in api.SpecReject) (*api.Waiting, error) {
	feedback, err := answerText("feedback", in.Feedback)
	if err != nil {
		return nil, err
	}
	return s.change(ctx, ticket, func(q *storage.Queries, p db.Project, t *api.Ticket) error {
		spec, err := proposed(ctx, q, t.Id, in.Spec)
		if err != nil {
			return err
		}
		if err := q.SetSpecStatus(ctx, db.SetSpecStatusParams{ID: spec.ID, Status: "rejected"}); err != nil {
			return err
		}
		now := storage.Now()
		if _, err := q.CreateQuestion(ctx, db.CreateQuestionParams{
			TicketID: t.Id, AskedBy: spec.ProposedBy, Question: rejectedSpec, Choices: "[]", Answer: feedback, AskedAt: now, AnsweredAt: now,
		}); err != nil {
			return err
		}
		return answered(ctx, q, p, t.Id)
	})
}

// proposed is the ticket's proposed spec, if it is the one with this id: the
// user decides about what they saw.
func proposed(ctx context.Context, q *storage.Queries, ticket, id string) (db.Spec, error) {
	spec, err := q.GetProposedSpec(ctx, ticket)
	if storage.IsNotFound(err) {
		return spec, NewError(CodeConflict, ticket+" has no spec that waits for approval", err)
	}
	if err == nil && strconv.FormatInt(spec.ID, 10) != id {
		return spec, NewError(CodeConflict, "another spec was proposed for "+ticket+" meanwhile. Look at that one", nil)
	}
	return spec, err
}

// change runs fn for a ticket, and returns what waits for it then.
func (s *QuestionService) change(ctx context.Context, ticket string, fn func(*storage.Queries, db.Project, *api.Ticket) error) (*api.Waiting, error) {
	var out *api.Waiting
	err := s.store.Tx(ctx, func(q *storage.Queries) error {
		p, t, err := ticketAndProject(ctx, q, ticket)
		if err != nil {
			return err
		}
		if err := fn(q, p, t); err != nil {
			return err
		}
		out, err = waiting(ctx, q, nil, t.Id, true)
		return err
	})
	return out, err
}

func ticketAndProject(ctx context.Context, q *storage.Queries, id string) (db.Project, *api.Ticket, error) {
	row, t, err := getTicket(ctx, q, id)
	if err != nil {
		return db.Project{}, nil, err
	}
	p, err := q.GetProject(ctx, row.Ticket.ProjectID)
	return p, t, err
}

func toQuestion(r db.Question, title string) (api.Question, error) {
	choices := []string{}
	if err := json.Unmarshal([]byte(r.Choices), &choices); err != nil {
		return api.Question{}, fmt.Errorf("reading the choices of question %d: %w", r.ID, err)
	}
	return api.Question{
		Id: strconv.FormatInt(r.ID, 10), Ticket: r.TicketID, TicketTitle: title, Question: r.Question, Choices: choices, Suggestion: r.Suggestion,
		Answer: r.Answer, AskedBy: r.AskedBy, AskedAt: r.AskedAt, AnsweredAt: present(r.AnsweredAt),
	}, nil
}

func toSpec(r db.Spec, title string, used api.Tokens) api.Spec {
	return api.Spec{Id: strconv.FormatInt(r.ID, 10), Ticket: r.TicketID, TicketTitle: title, Text: r.Text, ProposedBy: r.ProposedBy, ProposedAt: r.ProposedAt, Tokens: used}
}
