package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/events"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

func (a *app) webhookCommand() *cobra.Command {
	webhook := a.usesAPI(a.printsJSON(&cobra.Command{
		Use:   "webhook",
		Short: "Send events to a URL, and see what was sent",
	}))

	create := &cobra.Command{
		Use:   "create <url>",
		Short: "Create a webhook",
		Long: "Create a webhook: from now on, events of the types given with --event are sent to\n" +
			"the URL. Secrets and header values can't be read back.",
		Example: `  ticketer webhook create http://localhost:8080/hook --event ticket.moved --project WEB --to-column done
  ticketer webhook create http://localhost:8080/hook --event '*' --generate-secret
  ticketer webhook create http://localhost:8080/hook --event '*' --header-env Authorization=HOOK_AUTH`,
		Args:              arguments("url"),
		ValidArgsFunction: completeArgs(),
		RunE:              a.createWebhook,
	}
	a.addWebhookFlags(create)

	update := &cobra.Command{
		Use:   "update <webhook>",
		Short: "Change the given fields of a webhook",
		Long: "Change the given fields of a webhook. Headers that aren't named stay as they are.\n" +
			"An empty --project or --to-column stands for all of them.",
		Example: `  ticketer webhook update 1 --enabled=false
  ticketer webhook update 1 --ask-secret --remove-header Authorization`,
		Args:              arguments("webhook"),
		ValidArgsFunction: completeArgs(a.completeWebhook),
		RunE:              a.updateWebhook,
	}
	update.Flags().String("url", "", "where to send events")
	a.addWebhookFlags(update)
	update.Flags().Bool("no-secret", false, "stop signing requests")
	update.Flags().StringArray("remove-header", nil, "remove the request header with this `name`")
	completeFlag(update, "url", nil)
	completeFlag(update, "remove-header", nil)

	remove := &cobra.Command{
		Use:               "delete <webhook>",
		Short:             "Delete a webhook and its deliveries",
		Args:              arguments("webhook"),
		ValidArgsFunction: completeArgs(a.completeWebhook),
		RunE:              a.deleteWebhook,
	}
	addYes(remove)

	deliveries := &cobra.Command{
		Use:               "deliveries <webhook>",
		Example:           "  ticketer webhook deliveries 1 --status failed",
		Short:             "List what a webhook sent, newest first",
		Args:              arguments("webhook"),
		ValidArgsFunction: completeArgs(a.completeWebhook),
		RunE:              a.listDeliveries,
	}
	deliveries.Flags().String("status", "", "only pending, succeeded or failed")
	deliveries.Flags().String("before", "", "only those before the `delivery` with this id")
	deliveries.Flags().Int("limit", 0, "at most this `many`, up to 500 (default: 100)")
	completeFlag(deliveries, "status", oneOf(api.DeliveryPending, api.DeliverySucceeded, api.DeliveryFailed))

	webhook.AddCommand(
		&cobra.Command{
			Use:               "list",
			Short:             "List the webhooks",
			Args:              arguments(),
			ValidArgsFunction: completeArgs(),
			RunE:              a.listWebhooks,
		},
		&cobra.Command{
			Use:               "show <webhook>",
			Short:             "Show a webhook, without its secret and header values",
			Args:              arguments("webhook"),
			ValidArgsFunction: completeArgs(a.completeWebhook),
			RunE:              a.showWebhook,
		},
		create, update, remove,
		&cobra.Command{
			Use:               "test <webhook>",
			Short:             "Send a sample event now; exits with 1 if the receiver doesn't take it",
			Args:              arguments("webhook"),
			ValidArgsFunction: completeArgs(a.completeWebhook),
			RunE:              a.testWebhook,
		},
		deliveries,
		&cobra.Command{
			Use:               "redeliver <webhook> <delivery>",
			Short:             "Send a delivery again",
			Args:              arguments("webhook", "delivery"),
			ValidArgsFunction: completeArgs(a.completeWebhook, a.completeDelivery),
			RunE:              a.redeliver,
		},
	)
	return webhook
}

// addWebhookFlags adds the flags for a webhook's fields, except the URL.
func (a *app) addWebhookFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringSlice("event", nil, "event `type` to send, or '*' for all; repeat it, or separate types with commas")
	f.String("project", "", "send only this `project`'s events")
	f.String("to-column", "", "of ticket.moved, send only moves into this `column`")
	f.Bool("enabled", true, "whether it sends anything; --enabled=false pauses it")
	f.Int("retry-limit", 0, "how `often` to retry a delivery, up to 20 (default: 8 for a new webhook)")
	addSecretFlags(cmd)
	completeFlag(cmd, "event", oneOf(append([]api.EventType{"*"}, events.Types...)...))
	completeFlag(cmd, "project", a.completeProject)
	completeFlag(cmd, "to-column", a.completeColumn(projectFlag))
}

// webhookFields reads the flags of addWebhookFlags. Those not used are nil.
func (a *app) webhookFields(cmd *cobra.Command) (in api.WebhookUpdate, generated bool, err error) {
	in.Project, in.ToColumn = given(cmd, "project"), given(cmd, "to-column")
	if cmd.Flags().Changed("event") {
		types, _ := cmd.Flags().GetStringSlice("event")
		in.EventTypes = &types
	}
	if cmd.Flags().Changed("enabled") {
		enabled, _ := cmd.Flags().GetBool("enabled")
		in.Enabled = &enabled
	}
	if cmd.Flags().Changed("retry-limit") {
		limit, _ := cmd.Flags().GetInt("retry-limit")
		in.RetryLimit = &limit
	}
	if in.Secret, generated, err = a.secret(cmd); err != nil {
		return in, false, err
	}
	headers, err := a.headers(cmd)
	if err != nil {
		return in, false, err
	}
	change := make(map[string]*string)
	for name, value := range headers {
		change[name] = &value
	}
	remove, _ := cmd.Flags().GetStringArray("remove-header") // only update has it
	for _, name := range remove {
		if name = http.CanonicalHeaderKey(name); change[name] != nil {
			return in, false, &usageError{fmt.Sprintf("the header %s can't be both set and removed", name)}
		}
		change[name] = nil
	}
	if len(change) > 0 {
		in.Headers = &change
	}
	return in, generated, nil
}

func (a *app) listWebhooks(cmd *cobra.Command, _ []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	webhooks, err := c.ListWebhooks(cmd.Context())
	if err != nil {
		return err
	}
	rows := make([][]string, len(webhooks))
	for i, w := range webhooks {
		project := "all"
		if w.Project != nil {
			project = *w.Project
		}
		rows[i] = []string{w.Id, yesNo(w.Enabled), yesNo(w.HasSecret), project, strings.Join(w.EventTypes, ","), w.Url}
	}
	return a.table("webhooks", []string{"ID", "ENABLED", "SECRET", "PROJECT", "EVENTS", "URL"}, rows)
}

func (a *app) showWebhook(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	w, err := c.GetWebhook(cmd.Context(), args[0])
	if err != nil {
		return err
	}
	secret := "not set, so requests are not signed"
	if w.HasSecret {
		secret = "set, so requests are signed"
	}
	return a.details("",
		[2]string{"ID", w.Id}, [2]string{"URL", w.Url}, [2]string{"Enabled", yesNo(w.Enabled)},
		[2]string{"Events", strings.Join(w.EventTypes, ", ")}, [2]string{"Project", deref(w.Project)},
		[2]string{"To column", deref(w.ToColumn)}, [2]string{"Secret", secret},
		[2]string{"Headers", strings.Join(w.HeaderNames, ", ")}, [2]string{"Retries", strconv.Itoa(w.RetryLimit)},
		[2]string{"Created", localTime(w.CreatedAt)}, [2]string{"Updated", localTime(w.UpdatedAt)})
}

func (a *app) createWebhook(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err // before asking for secrets
	}
	fields, generated, err := a.webhookFields(cmd)
	if err != nil {
		return err
	}
	in := api.WebhookCreate{
		Url: args[0], EventTypes: []string{}, Project: fields.Project, ToColumn: fields.ToColumn,
		Secret: fields.Secret, Enabled: fields.Enabled, RetryLimit: fields.RetryLimit,
	}
	if fields.EventTypes != nil {
		in.EventTypes = *fields.EventTypes
	}
	if fields.Headers != nil {
		headers := make(map[string]string)
		for name, value := range *fields.Headers {
			headers[name] = *value
		}
		in.Headers = &headers
	}
	w, err := c.CreateWebhook(cmd.Context(), in)
	if err != nil {
		return err
	}
	return a.savedWebhook("Created", w, fields.Secret, generated)
}

func (a *app) updateWebhook(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	in, generated, err := a.webhookFields(cmd)
	if err != nil {
		return err
	}
	in.Url = given(cmd, "url")
	if in == (api.WebhookUpdate{}) {
		return &usageError{"nothing to change: use a flag for each field to change"}
	}
	w, err := c.UpdateWebhook(cmd.Context(), args[0], in)
	if err != nil {
		return err
	}
	return a.savedWebhook("Updated", w, in.Secret, generated)
}

// savedWebhook says what happened. A generated secret goes to stderr, so that
// stdout is the same as without it.
func (a *app) savedWebhook(done string, w api.Webhook, secret *string, generated bool) error {
	with := "without a secret"
	if w.HasSecret {
		with = "with a secret"
	}
	err := a.say("%s webhook %s, %s: %s", done, w.Id, with, w.Url)
	if generated {
		fmt.Fprintf(a.errOut, "Secret: %s\nKeep it now: it can't be shown again.\n", *secret)
	}
	return err
}

func (a *app) deleteWebhook(cmd *cobra.Command, args []string) error {
	yes, err := a.confirmed(cmd)
	if err != nil {
		return err
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	w, err := c.GetWebhook(cmd.Context(), args[0])
	if err != nil {
		return err
	}
	if !yes {
		if err := a.confirm(fmt.Sprintf("Delete webhook %s: %s, and its deliveries?", w.Id, w.Url)); err != nil {
			return err
		}
	}
	if err := c.DeleteWebhook(cmd.Context(), w.Id); err != nil {
		return err
	}
	return a.say("Deleted webhook %s: %s", w.Id, w.Url)
}

func (a *app) testWebhook(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	d, err := c.TestWebhook(cmd.Context(), args[0])
	if err != nil {
		return err
	}
	took := ""
	if d.DurationMs != nil {
		took = strconv.Itoa(*d.DurationMs) + " ms"
	}
	if err := a.details(deref(d.ResponseBody),
		[2]string{"Status", string(d.Status)}, [2]string{"HTTP status", number(d.StatusCode)},
		[2]string{"Error", deref(d.Error)}, [2]string{"Took", took}); err != nil {
		return err
	}
	if d.Status != api.DeliverySucceeded {
		return errors.New("the test failed: " + deref(d.Error))
	}
	return nil
}

func (a *app) listDeliveries(cmd *cobra.Command, args []string) error {
	params := api.ListWebhookDeliveriesParams{
		Status: (*api.WebhookDeliveryStatus)(given(cmd, "status")), Before: given(cmd, "before"),
	}
	if cmd.Flags().Changed("limit") {
		limit, _ := cmd.Flags().GetInt("limit")
		params.Limit = &limit
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	deliveries, err := c.ListWebhookDeliveries(cmd.Context(), args[0], params)
	if err != nil {
		return err
	}
	rows := make([][]string, len(deliveries))
	for i, d := range deliveries {
		var result []string
		for _, s := range []string{deref(d.Error), excerpt(deref(d.ResponseBody))} {
			if s != "" {
				result = append(result, s)
			}
		}
		rows[i] = []string{d.Id, localTime(d.CreatedAt), d.EventType, d.EventId, string(d.Reason), string(d.Status),
			strconv.Itoa(d.Attempts), number(d.StatusCode), strings.Join(result, ": ")}
	}
	return a.table("deliveries", []string{"ID", "CREATED", "EVENT", "EVENT ID", "REASON", "STATUS", "ATTEMPTS", "HTTP", "RESULT"}, rows)
}

func (a *app) redeliver(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	d, err := c.RedeliverWebhookDelivery(cmd.Context(), args[0], args[1])
	if err != nil {
		return err
	}
	return a.say("Sending it again as delivery %s", d.Id)
}

func (a *app) completeWebhook(ctx context.Context, cmd *cobra.Command, _ []string) []string {
	c, err := a.client(cmd)
	if err != nil {
		return nil
	}
	webhooks, _ := c.ListWebhooks(ctx)
	return suggestions(webhooks, func(w api.Webhook) (string, string) { return w.Id, w.Url })
}

func (a *app) completeDelivery(ctx context.Context, cmd *cobra.Command, args []string) []string {
	c, err := a.client(cmd)
	if err != nil {
		return nil
	}
	deliveries, _ := c.ListWebhookDeliveries(ctx, args[0], api.ListWebhookDeliveriesParams{})
	return suggestions(deliveries, func(d api.WebhookDelivery) (string, string) {
		return d.Id, d.EventType + " " + string(d.Status)
	})
}

// excerpt is the start of a long text, for a table.
func excerpt(s string) string {
	const most = 60
	r := []rune(strings.TrimSpace(cleanLine(s)))
	if len(r) > most {
		return string(r[:most]) + "…"
	}
	return string(r)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func number(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}
