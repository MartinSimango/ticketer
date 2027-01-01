package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

// noPermissions is the value of --allow for a plugin that asks for nothing.
const noPermissions = "none"

func (a *app) pluginCommand() *cobra.Command {
	plugin := a.usesAPI(a.printsJSON(&cobra.Command{
		Use:   "plugin",
		Short: "Manage Lua plugins, and what they may do",
		Long: "Manage Lua plugins, and what they may do. They are the files in plugins/ in the\n" +
			"config directory, ~/.ticketer by default, and those in built-in/, which come with\n" +
			"Ticketer. Only those you enable run.",
	}))

	enable := &cobra.Command{
		Use:   "enable <plugin>",
		Short: "Grant a plugin what it asks for, and load it",
		Long: "Grant a plugin what it asks for, and load it. It shows the permissions and asks\n" +
			"first. Without a terminal, --allow has to name exactly what the plugin asks for.",
		Example: `  ticketer plugin enable notify
  ticketer plugin enable notify --allow tickets:read --allow network:hooks.example.com`,
		Args:              arguments("plugin"),
		ValidArgsFunction: completeArgs(a.completePlugin),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.enableScript(cmd, "plugin", args[0], (*client.Client).GetPlugin, (*client.Client).EnablePlugin)
		},
	}
	enable.Flags().StringSlice("allow", nil, "don't ask, and grant this `permission`; repeat it for each one the plugin asks for, or use none if it asks for nothing")
	completeFlag(enable, "allow", a.completePluginPermission)

	plugin.AddCommand(
		&cobra.Command{
			Use:               "list",
			Short:             "List the plugins: what they are for, what they ask for and what is wrong",
			Args:              arguments(),
			ValidArgsFunction: completeArgs(),
			RunE:              a.listPlugins,
		},
		enable,
		&cobra.Command{
			Use:               "disable <plugin>",
			Short:             "Stop a plugin at once, until it is enabled again",
			Args:              arguments("plugin"),
			ValidArgsFunction: completeArgs(a.completePlugin),
			RunE:              a.disablePlugin,
		},
		&cobra.Command{
			Use:   "reload [plugin]",
			Short: "Load a plugin again after changing it, or all of them",
			Long: "Load a plugin again after changing it, or all of them. One that can't be loaded\n" +
				"goes on as it was. It exits with 1 if something is wrong with a plugin.",
			Args:              atMostOne("plugin"),
			ValidArgsFunction: completeArgs(a.completePlugin),
			RunE:              a.reloadPlugins,
		},
	)
	return plugin
}

func (a *app) runCommand() *cobra.Command {
	run := a.usesAPI(a.printsJSON(&cobra.Command{
		Use:   "run <script>",
		Short: "Run a Lua script once in the daemon, and print what it logs",
		Long: "Run a Lua script once in the daemon, and print what it logs. It runs in the\n" +
			"sandbox of plugins and may do only what --allow says. Use - to read it from\n" +
			"stdin. It exits with 1 if the script fails.",
		Example: `  ticketer run ./report.lua --allow tickets:read
  ticketer run ./cleanup.lua --allow tickets:read --allow tickets:write`,
		Args: arguments("script"),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return []string{"lua"}, cobra.ShellCompDirectiveFilterFileExt
		},
		RunE: a.runScript,
	}))
	run.Flags().StringSlice("allow", nil, "let the script do this: tickets:read, tickets:write, projects:read, projects:write, agents:start or network:<host>; repeat the `permission` flag for each")
	completeFlag(run, "allow", oneOf("tickets:read", "tickets:write", "projects:read", "projects:write", "agents:start", "network:"))
	return run
}

func (a *app) listPlugins(cmd *cobra.Command, _ []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	plugins, err := c.ListPlugins(cmd.Context())
	if err != nil {
		return err
	}
	return a.pluginTable(plugins)
}

func (a *app) pluginTable(plugins []api.Plugin) error {
	rows := make([][]string, len(plugins))
	for i, p := range plugins {
		rows[i] = []string{p.Name, stateText(p.State), p.Description, p.File, permissionList(p.Permissions), deref(p.Error)}
	}
	return a.table("plugins", []string{"NAME", "STATE", "DESCRIPTION", "FILE", "ASKS FOR", "ERROR"}, rows)
}

func stateText(s api.PluginState) string { return strings.ReplaceAll(string(s), "_", " ") }

func permissionList(permissions []string) string {
	if len(permissions) == 0 {
		return "nothing"
	}
	return strings.Join(permissions, ", ")
}

// enableScript enables a plugin, or an automation as one.
func (a *app) enableScript(cmd *cobra.Command, noun, name string,
	get func(*client.Client, context.Context, string) (api.Plugin, error),
	enable func(*client.Client, context.Context, string, []string) (api.Plugin, error),
) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	// What is sent is what the person saw or wrote. The daemon refuses it if
	// the plugin asks for something else.
	var permissions []string
	if cmd.Flags().Changed("allow") {
		if permissions, err = allowed(cmd); err != nil {
			return err
		}
	} else {
		p, err := get(c, cmd.Context(), name)
		if err != nil {
			return err
		}
		if p.State == api.PluginFailed && p.Error != nil && p.ErrorAt == nil { // what it asks for isn't known
			return errors.New(*p.Error)
		}
		permissions = p.Permissions
		if !a.interactive {
			flags := " --allow " + noPermissions
			if len(permissions) > 0 {
				flags = " --allow " + strings.Join(permissions, " --allow ")
			}
			return &usageError{fmt.Sprintf("there is no terminal to ask on. The %s %s asks for %s. If that is all right, add%s",
				noun, p.Name, permissionList(permissions), flags)}
		}
		a.showPermissions(noun, p)
		if !a.agrees("Enable it?") {
			return errors.New("the " + noun + " was not enabled")
		}
	}
	p, err := enable(c, cmd.Context(), name, permissions)
	if err != nil {
		return err
	}
	if err := a.say("Enabled the %s %s. It may: %s", noun, p.Name, permissionList(p.Granted)); err != nil {
		return err
	}
	return scriptProblem(noun, p)
}

// allowed reads --allow. An empty value is likely a script's unset variable.
func allowed(cmd *cobra.Command) ([]string, error) {
	list, _ := cmd.Flags().GetStringSlice("allow")
	out := []string{}
	for _, p := range list {
		switch p = strings.TrimSpace(p); p {
		case "":
			return nil, &usageError{"--allow needs a permission, or " + noPermissions}
		case noPermissions:
			if len(list) > 1 {
				return nil, &usageError{"--allow " + noPermissions + " can't be used with other permissions"}
			}
		default:
			out = append(out, p)
		}
	}
	if len(list) == 0 {
		return nil, &usageError{"--allow needs a permission, or " + noPermissions}
	}
	return out, nil
}

// showPermissions tells a person, on stderr, what they are about to grant.
func (a *app) showPermissions(noun string, p api.Plugin) {
	if p.Description != "" {
		fmt.Fprintf(a.errOut, "%s: %s\n\n", cleanLine(p.Name), cleanLine(p.Description))
	}
	fmt.Fprintf(a.errOut, "The %s %s, %s,", noun, cleanLine(p.Name), cleanLine(p.File))
	if len(p.Permissions) == 0 {
		fmt.Fprintln(a.errOut, " asks for no permissions. It can only write to the log.")
	} else {
		fmt.Fprintln(a.errOut, " asks to:")
		for _, permission := range p.Permissions {
			fmt.Fprintf(a.errOut, "  - %s (%s)\n", cleanLine(explainPermission(permission)), cleanLine(permission))
		}
	}
	if p.BuiltIn {
		fmt.Fprintln(a.errOut, "It comes with Ticketer.")
		return
	}
	fmt.Fprintln(a.errOut, "Whoever can change this file can use what you grant, without you being asked again.")
}

// explainPermission says what a permission means.
func explainPermission(permission string) string {
	switch permission {
	case "tickets:read":
		return "read all tickets, and see each change to them"
	case "tickets:write":
		return "create, change and move tickets in all projects"
	case "projects:read":
		return "read all projects and their columns, and see each change to them"
	case "projects:write":
		return "change projects and their columns"
	case "agents:start":
		return "start a coding agent in the folders of your sources, where it works as you, with your account and your settings"
	}
	if action, ok := strings.CutPrefix(permission, "action:"); ok {
		return "run the action " + action + ", which can do all that you granted its plugin"
	}
	host, ok := strings.CutPrefix(permission, "network:")
	if !ok {
		return "do something that this version of the command doesn't know"
	}
	if i := strings.LastIndexByte(host, ':'); i >= 0 && !strings.HasSuffix(host, "]") {
		return "send anything it can read to " + host[:i] + ", on port " + host[i+1:]
	}
	return "send anything it can read to " + host + ", on ports 80 and 443"
}

func (a *app) disablePlugin(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	p, err := c.DisablePlugin(cmd.Context(), args[0])
	if err != nil {
		return err
	}
	return a.say("Disabled the plugin %s", p.Name)
}

func (a *app) reloadPlugins(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	if len(args) > 0 {
		p, err := c.ReloadPlugin(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		if err := a.say("The plugin %s is now: %s", p.Name, stateText(p.State)); err != nil {
			return err
		}
		return scriptProblem("plugin", p)
	}
	plugins, err := c.ReloadPlugins(cmd.Context())
	if err != nil {
		return err
	}
	if err := a.pluginTable(plugins); err != nil {
		return err
	}
	for _, p := range plugins {
		if err := scriptProblem("plugin", p); err != nil {
			return err
		}
	}
	return nil
}

// scriptProblem is what is wrong with a plugin or an automation, if anything.
func scriptProblem(noun string, p api.Plugin) error {
	switch {
	case p.State == api.PluginNeedsPermission:
		return fmt.Errorf(`the %[1]s %[2]s asks for something you didn't grant, so it doesn't run. "ticketer %[1]s enable %[2]s" shows what`, noun, p.Name)
	case p.Error != nil && p.State == api.PluginRunning:
		return fmt.Errorf("the %s %s has a problem, but is still running: %s", noun, p.Name, *p.Error)
	case p.Error != nil:
		return fmt.Errorf("the %s %s doesn't run: %s", noun, p.Name, *p.Error)
	}
	return nil
}

func (a *app) runScript(cmd *cobra.Command, args []string) error {
	permissions := []string{}
	if cmd.Flags().Changed("allow") {
		var err error
		if permissions, err = allowed(cmd); err != nil {
			return err
		}
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	source, err := a.readText(args[0])
	if err != nil {
		return fmt.Errorf("reading the script: %w", err)
	}
	name := "stdin"
	if args[0] != "-" {
		name = scriptName(args[0])
	}
	res, err := c.RunScript(cmd.Context(), api.ScriptRun{Source: source, Name: &name, Permissions: &permissions})
	if err != nil {
		return err
	}
	if a.json {
		err = a.print(nil)
	} else {
		err = a.printLog(res)
	}
	if err == nil && res.Error != nil {
		err = errors.New(*res.Error)
	}
	return err
}

// scriptName is a file's name as the API takes it.
func scriptName(path string) string {
	name := []rune(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '_'
	}, filepath.Base(path)))
	return string(name[max(0, len(name)-100):])
}

// printLog prints what a script logged. Warnings and errors go to stderr.
func (a *app) printLog(res api.ScriptResult) error {
	for _, m := range res.Log {
		out, prefix := a.out, ""
		if m.Level != api.LogInfo {
			out, prefix = a.errOut, string(m.Level)+": "
		}
		if _, err := fmt.Fprintln(out, prefix+cleanText(m.Message)); err != nil {
			return err
		}
	}
	if res.Dropped > 0 {
		fmt.Fprintf(a.errOut, "%d more messages were left out\n", res.Dropped)
	}
	return nil
}

func (a *app) completePlugin(ctx context.Context, cmd *cobra.Command, _ []string) []string {
	c, err := a.client(cmd)
	if err != nil {
		return nil
	}
	plugins, _ := c.ListPlugins(ctx)
	return suggestions(plugins, func(p api.Plugin) (string, string) { return p.Name, stateText(p.State) })
}

// completePluginPermission suggests what the plugin asks for.
func (a *app) completePluginPermission(ctx context.Context, cmd *cobra.Command, args []string) []string {
	c, err := a.client(cmd)
	if err != nil || len(args) == 0 {
		return nil
	}
	p, err := c.GetPlugin(ctx, args[0])
	if err != nil {
		return nil
	}
	return suggestions(p.Permissions, func(s string) (string, string) { return s, explainPermission(s) })
}
