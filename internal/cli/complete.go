package cli

import (
	"context"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

// completionTimeout keeps a daemon that doesn't answer from blocking the shell.
const completionTimeout = time.Second

// completer suggests values, each with an optional description after a tab.
// args are the arguments before the one to complete.
type completer func(ctx context.Context, cmd *cobra.Command, args []string) []string

// completeArgs completes the first argument with the first completer, and so
// on. The arguments after them, and those with a nil one, get no suggestions.
func completeArgs(fs ...completer) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
		if len(args) >= len(fs) {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return suggest(fs[len(args)], cmd, args, prefix)
	}
}

func completeFlag(cmd *cobra.Command, flag string, f completer) {
	err := cmd.RegisterFlagCompletionFunc(flag, func(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
		return suggest(f, cmd, args, prefix)
	})
	if err != nil {
		panic(err) // there is no such flag
	}
}

func suggest(f completer, cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
	if f == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	ctx, cancel := context.WithTimeout(context.Background(), completionTimeout)
	defer cancel()
	var out []string
	for _, s := range f(ctx, cmd, args) {
		if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
			out = append(out, s)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveKeepOrder
}

func oneOf[T ~string](values ...T) completer {
	return func(context.Context, *cobra.Command, []string) []string {
		out := make([]string, len(values))
		for i, v := range values {
			out[i] = string(v)
		}
		return out
	}
}

func (a *app) completeProject(ctx context.Context, cmd *cobra.Command, _ []string) []string {
	c, err := a.client(cmd)
	if err != nil {
		return nil
	}
	projects, _ := c.ListProjects(ctx)
	return suggestions(projects, func(p api.Project) (string, string) { return p.Key, p.Name })
}

func (a *app) completeTicket(ctx context.Context, cmd *cobra.Command, _ []string) []string {
	c, err := a.client(cmd)
	if err != nil {
		return nil
	}
	tickets, _ := c.ListTickets(ctx, api.ListTicketsParams{})
	return suggestions(tickets, func(t api.Ticket) (string, string) { return t.Id, t.Title })
}

// completeColumn suggests the columns of the project that a command is about.
func (a *app) completeColumn(project func(cmd *cobra.Command, args []string) string) completer {
	return func(ctx context.Context, cmd *cobra.Command, args []string) []string {
		ref := project(cmd, args)
		c, err := a.client(cmd)
		if err != nil || ref == "" {
			return nil
		}
		columns, _ := c.ListColumns(ctx, ref)
		return suggestions(columns, func(c api.Column) (string, string) { return c.Slug, c.Name })
	}
}

// completeSource suggests the sources of that project.
func (a *app) completeSource(project func(cmd *cobra.Command, args []string) string) completer {
	return func(ctx context.Context, cmd *cobra.Command, args []string) []string {
		ref := project(cmd, args)
		c, err := a.client(cmd)
		if err != nil || ref == "" {
			return nil
		}
		sources, _ := c.ListSources(ctx, ref)
		return suggestions(sources, func(s api.Source) (string, string) { return s.Slug, s.Name })
	}
}

func suggestions[T any](items []T, describe func(T) (value, description string)) []string {
	out := make([]string, len(items))
	for i, item := range items {
		value, description := describe(item)
		out[i] = cleanLine(value) + "\t" + cleanLine(description)
	}
	return out
}

// Where a command names its project, for completeColumn.

func projectFlag(cmd *cobra.Command, _ []string) string {
	project, _ := cmd.Flags().GetString("project")
	return project
}

func projectArg(_ *cobra.Command, args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

func projectOfTicket(cmd *cobra.Command, args []string) string {
	ticket := projectArg(cmd, args)
	return ticket[:max(0, strings.LastIndexByte(ticket, '-'))]
}
