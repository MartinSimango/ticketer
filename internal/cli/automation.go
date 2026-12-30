package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

func (a *app) automationCommand() *cobra.Command {
	automation := a.usesAPI(a.printsJSON(&cobra.Command{
		Use:   "automation",
		Short: "Manage automation rules, and see what they did",
		Long: "Manage automation rules, and see what they did. An automation is a file with\n" +
			"rules, in automations/ in the config directory, ~/.ticketer by default.\n" +
			"Only those you enable run.",
	}))

	enable := &cobra.Command{
		Use:   "enable <automation>",
		Short: "Grant an automation what it asks for, and load it",
		Long: "Grant an automation what it asks for, and load it. It shows the permissions and\n" +
			"asks first. Without a terminal, --allow has to name exactly what it asks for.",
		Example: `  ticketer automation enable triage
  ticketer automation enable triage --allow tickets:read --allow tickets:write`,
		Args:              arguments("automation"),
		ValidArgsFunction: completeArgs(a.completeAutomation),
		RunE: func(cmd *cobra.Command, args []string) error {
			var out api.Automation
			err := a.enableScript(cmd, "automation", args[0],
				func(c *client.Client, ctx context.Context, name string) (api.Plugin, error) {
					got, err := c.GetAutomation(ctx, name)
					return asPlugin(got), err
				},
				func(c *client.Client, ctx context.Context, name string, permissions []string) (_ api.Plugin, err error) {
					out, err = c.EnableAutomation(ctx, name, permissions)
					return asPlugin(out), err
				})
			if err != nil {
				return err
			}
			return ruleProblem(out)
		},
	}
	enable.Flags().StringSlice("allow", nil, "don't ask, and grant this `permission`; repeat it for each one the automation asks for, or use none if it asks for nothing")
	completeFlag(enable, "allow", a.completeAutomationPermission)

	history := &cobra.Command{
		Use:               "history [automation]",
		Example:           "  ticketer automation history triage --status failed",
		Short:             "List what rules did, newest first",
		Args:              atMostOne("automation"),
		ValidArgsFunction: completeArgs(a.completeAutomation),
		RunE:              a.automationHistory,
	}
	history.Flags().String("rule", "", "only this `rule`")
	history.Flags().String("status", "", "only running, retrying, succeeded, failed or cancelled")
	history.Flags().String("before", "", "only those before the `run` with this id")
	history.Flags().Int("limit", 0, "at most this `many`, up to 500 (default: 100)")
	completeFlag(history, "status", oneOf(api.RunRunning, api.RunRetrying, api.RunSucceeded, api.RunFailed, api.RunCancelled))

	automation.AddCommand(
		&cobra.Command{
			Use:               "list",
			Short:             "List the automations with their rules, and what is wrong with them",
			Args:              arguments(),
			ValidArgsFunction: completeArgs(),
			RunE:              a.listAutomations,
		},
		enable,
		&cobra.Command{
			Use:               "disable <automation>",
			Short:             "Stop an automation at once, until it is enabled again",
			Args:              arguments("automation"),
			ValidArgsFunction: completeArgs(a.completeAutomation),
			RunE:              a.disableAutomation,
		},
		&cobra.Command{
			Use:   "reload [automation]",
			Short: "Load an automation again after changing it, or all of them",
			Long: "Load an automation again after changing it, or all of them. One that can't be\n" +
				"loaded goes on as it was. It exits with 1 if something is wrong with one.",
			Args:              atMostOne("automation"),
			ValidArgsFunction: completeArgs(a.completeAutomation),
			RunE:              a.reloadAutomations,
		},
		history,
	)
	return automation
}

// asPlugin is an automation as the functions for plugins take it.
func asPlugin(a api.Automation) api.Plugin {
	return api.Plugin{Name: a.Name, File: a.File, State: a.State, Permissions: a.Permissions, Granted: a.Granted, Error: a.Error, ErrorAt: a.ErrorAt}
}

// ruleProblem is what is wrong with a rule, if anything.
func ruleProblem(a api.Automation) error {
	for _, r := range a.Rules {
		if r.Problem != nil {
			return fmt.Errorf("the rule %s of the automation %s can't work: %s", r.Name, a.Name, *r.Problem)
		}
	}
	return nil
}

func (a *app) listAutomations(cmd *cobra.Command, _ []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	automations, err := c.ListAutomations(cmd.Context())
	if err != nil {
		return err
	}
	return a.automationTable(automations)
}

// automationTable has a row for each rule, and one for a file without any.
func (a *app) automationTable(automations []api.Automation) error {
	var rows [][]string
	for _, f := range automations {
		first := len(rows)
		for _, r := range f.Rules {
			rows = append(rows, []string{f.Name, stateText(f.State), r.Name, string(r.On), r.Run, deref(r.Problem)})
		}
		if len(f.Rules) == 0 {
			rows = append(rows, []string{f.Name, stateText(f.State), "", "", "", ""})
		}
		if f.Error != nil {
			rows[first][5] = strings.TrimSuffix(*f.Error+"; "+rows[first][5], "; ")
		}
	}
	return a.table("automations", []string{"NAME", "STATE", "RULE", "ON", "RUNS", "ERROR"}, rows)
}

func (a *app) disableAutomation(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	out, err := c.DisableAutomation(cmd.Context(), args[0])
	if err != nil {
		return err
	}
	return a.say("Disabled the automation %s", out.Name)
}

func (a *app) reloadAutomations(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	var automations []api.Automation
	if len(args) > 0 {
		one, err := c.ReloadAutomation(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		automations = append(automations, one)
		err = a.say("The automation %s is now: %s", one.Name, stateText(one.State))
		if err != nil {
			return err
		}
	} else {
		if automations, err = c.ReloadAutomations(cmd.Context()); err != nil {
			return err
		}
		if err := a.automationTable(automations); err != nil {
			return err
		}
	}
	for _, f := range automations {
		if err := scriptProblem("automation", asPlugin(f)); err != nil {
			return err
		}
		if err := ruleProblem(f); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) automationHistory(cmd *cobra.Command, args []string) error {
	params := api.ListAutomationRunsParams{
		Rule: given(cmd, "rule"), Status: (*api.AutomationRunStatus)(given(cmd, "status")), Before: given(cmd, "before"),
	}
	if len(args) > 0 {
		params.Automation = &args[0]
	}
	if cmd.Flags().Changed("limit") {
		limit, _ := cmd.Flags().GetInt("limit")
		params.Limit = &limit
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	runs, err := c.ListAutomationRuns(cmd.Context(), params)
	if err != nil {
		return err
	}
	rows := make([][]string, len(runs))
	for i, r := range runs {
		took, result := "", deref(r.Error)
		if r.DurationMs != nil {
			took = strconv.Itoa(*r.DurationMs) + " ms"
		}
		if result == "" {
			result = deref(r.Result)
		}
		rows[i] = []string{r.Id, localTime(r.CreatedAt), r.Automation, r.Rule, string(r.EventType), r.EntityId, r.Action,
			string(r.Status), strconv.Itoa(r.Attempts), took, excerpt(result)}
	}
	return a.table("runs", []string{"ID", "CREATED", "AUTOMATION", "RULE", "EVENT", "ABOUT", "ACTION", "STATUS", "ATTEMPTS", "TOOK", "RESULT"}, rows)
}

func (a *app) completeAutomation(ctx context.Context, cmd *cobra.Command, _ []string) []string {
	c, err := a.client(cmd)
	if err != nil {
		return nil
	}
	automations, _ := c.ListAutomations(ctx)
	return suggestions(automations, func(f api.Automation) (string, string) { return f.Name, stateText(f.State) })
}

// completeAutomationPermission suggests what the automation asks for.
func (a *app) completeAutomationPermission(ctx context.Context, cmd *cobra.Command, args []string) []string {
	c, err := a.client(cmd)
	if err != nil || len(args) == 0 {
		return nil
	}
	f, err := c.GetAutomation(ctx, args[0])
	if err != nil {
		return nil
	}
	return suggestions(f.Permissions, func(s string) (string, string) { return s, explainPermission(s) })
}
