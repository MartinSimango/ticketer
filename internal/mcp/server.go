// Package mcp is Ticketer for AI agents: an MCP server built on the services,
// which the daemon serves over HTTP, and a bridge to it for clients that
// speak MCP over stdio.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/MartinSimango/ticketer/internal/agents"
	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/server/middleware"
	"github.com/MartinSimango/ticketer/internal/service"
)

// Path is where the daemon serves MCP.
const Path = "/mcp"

const instructions = `Ticketer is a local Kanban board. A project (key like WEB) has columns and tickets (ids like WEB-001). ` +
	`A ticket's status is the slug of the column it is in; a new project has backlog, todo, in_progress, under_review and done. ` +
	`Use summary and limit when listing the tickets of a big project, then get_ticket for the full text of one. ` +
	`list_sources says in which folders a project's code is. ` +
	`A new ticket goes in the backlog, unless it is ready to be worked on: it says what has to be true when it is finished, and nothing is left to ask the user. Then put it in todo. ` +
	`If you need a decision from the user who isn't there to ask, use ask_questions instead of guessing.`

// Services are what the tools call.
type Services struct {
	Projects *service.ProjectService
	Columns  *service.ColumnService
	// Only the user says where code is, and so where an agent works.
	Sources interface {
		List(ctx context.Context, project string) ([]api.Source, error)
	}
	Tickets *service.TicketService
	// Only the user answers questions, and approves specs.
	Questions interface {
		List(ctx context.Context, project, ticket string, all bool) (*api.Waiting, error)
		Ask(ctx context.Context, ticket string, in []service.Question) ([]api.Question, error)
		Propose(ctx context.Context, ticket, text string) (*api.Spec, error)
	}
	Events  *service.EventService
	Actions *service.ActionService
}

// NewHandler serves the tools over MCP's Streamable HTTP transport.
//
// It keeps no sessions: each request stands alone, so clients don't notice
// when the daemon restarts, and there is never an open stream that would hold
// up its shutdown. The tools never change while it runs, so there is nothing
// to notify clients of either.
func NewHandler(svc Services, version string) http.Handler {
	server := sdk.NewServer(&sdk.Implementation{Name: "ticketer", Version: version}, &sdk.ServerOptions{
		Instructions: instructions,
		// No ListChanged: without it, the SDK ends subscriptions at once.
		Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{}},
	})
	for _, t := range tools {
		server.AddTool(t.definition(), t.handler(svc))
	}
	return sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{
		Stateless:           true,
		JSONResponse:        true,
		MaxRequestBodyBytes: -1, // middleware.Body sets the limit
	})
}

// handler runs the tool for the SDK. Whatever goes wrong becomes a result
// that the agent can read.
func (t tool) handler(svc Services) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (res *sdk.CallToolResult, _ error) {
		// The SDK calls this on its own goroutine, where middleware.Recoverer
		// can't catch a panic.
		defer func() {
			if v := recover(); v != nil {
				slog.ErrorContext(ctx, "panic in an MCP tool", "requestId", middleware.GetRequestID(ctx),
					"tool", t.name, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
				res = failure("internal server error")
			}
		}()
		args, err := t.arguments(req.Params.Arguments)
		if err != nil {
			return failure(err.Error()), nil
		}
		out, err := t.run(agents.AskedByAgent(events.WithOrigin(ctx, events.OriginMCP, 0)), svc, args)
		if err != nil {
			return failure(t.message(ctx, err)), nil
		}
		res = result(out.data)
		if out.note != "" {
			res.Content = append(res.Content, &sdk.TextContent{Text: out.note})
		}
		return res, nil
	}
}

// message is what the agent is told about err. The details of internal errors
// are only logged.
func (t tool) message(ctx context.Context, err error) string {
	var svcErr *service.Error
	if errors.As(err, &svcErr) && svcErr.Code != service.CodeInternal {
		return svcErr.Message
	}
	slog.ErrorContext(ctx, "MCP tool failed", "requestId", middleware.GetRequestID(ctx), "tool", t.name, "error", err)
	return "internal server error"
}

func failure(message string) *sdk.CallToolResult {
	res := result(struct {
		Error string `json:"error"`
	}{message})
	res.IsError = true
	return res
}
