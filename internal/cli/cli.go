//go:generate go test -tags=unit -run ^TestCommandReference$ -update .

// Package cli is the ticketer command. Apart from serve, mcp, daemon,
// link and import, its commands are clients of the daemon's API.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/mcp"
	"github.com/MartinSimango/ticketer/internal/wire"
)

// serverEnv holds the address to use instead of the local daemon's.
const serverEnv = "TICKETER_SERVER"

// app is one run of the command.
type app struct {
	version     string
	in          io.Reader
	out, errOut io.Writer
	inTerminal  bool                   // stdin is a terminal
	outTerminal bool                   // stdout is a terminal
	interactive bool                   // someone can answer a question
	readHidden  func() (string, error) // reads a line without showing it

	// Flags of the commands that use the API.
	server string
	json   bool

	answer []byte // the API's last answer, for --json
}

// Run runs the command with the given arguments, and returns the exit code.
func Run(version string, args []string) int {
	terminal := func(f *os.File) bool { return isatty.IsTerminal(f.Fd()) }
	a := &app{
		version: version, in: os.Stdin, out: os.Stdout, errOut: os.Stderr,
		inTerminal:  terminal(os.Stdin),
		outTerminal: terminal(os.Stdout),
		interactive: terminal(os.Stdin) && terminal(os.Stdout) && terminal(os.Stderr),
		readHidden:  func() (string, error) { return readHidden(os.Stdin) },
	}
	return a.run(args)
}

func (a *app) run(args []string) int {
	root := a.root()
	root.SetArgs(importFlags(args))
	cmd, err := root.ExecuteC()
	return a.report(cmd, args, err)
}

const usageTemplate = `{{with or .Long .Short}}{{. | trimTrailingWhitespaces}}{{end}}

Usage: {{if .HasSubCommands}}{{.CommandPath}} <command>{{else}}{{.UseLine}}{{end}}{{if .HasExample}}

Examples:
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}

Commands:{{range .Commands}}{{if or .IsAvailableCommand (eq .Name "help")}}
  {{rpad .Name .NamePadding}} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

Flags:
{{.Flags.FlagUsages | trimTrailingWhitespaces}}{{end}}
`

func (a *app) root() *cobra.Command {
	cobra.EnableCommandSorting = false
	root := &cobra.Command{
		Use:           "ticketer",
		Short:         "Ticketer: a local-first, AI-extensible Kanban ticketing system.",
		SilenceErrors: true, // report prints them
		SilenceUsage:  true,
		Version:       a.version,
	}
	// Cobra prints the version for this flag, and would also add -v.
	root.Flags().Bool("version", false, "print only this command's version, for scripts")
	root.SetVersionTemplate("{{.Version}}\n")
	root.SetIn(a.in)
	root.SetOut(a.out)
	root.SetErr(a.errOut)
	root.SetUsageTemplate(usageTemplate)
	root.SetHelpTemplate(usageTemplate)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return &usageError{err.Error()} })
	help := &cobra.Command{
		Use:   "help [command]",
		Short: "Show the help of a command",
		RunE:  func(_ *cobra.Command, args []string) error { return showHelp(root, args) },
	}
	root.SetHelpCommand(help)
	root.AddCommand(
		a.ticketCommand(), a.questionsCommand(), a.agentCommand(), a.usageCommand(), a.projectCommand(), a.columnCommand(), a.sourceCommand(), a.labelCommand(), a.webhookCommand(), a.pluginCommand(), a.automationCommand(), a.runCommand(), a.tuiCommand(), a.openCommand(),
		a.daemonCommand(), a.linkCommand(),
		&cobra.Command{
			Use:   "serve",
			Short: "Run the server in the foreground",
			Args:  arguments(),
			RunE: func(*cobra.Command, []string) error {
				if code := wire.Run(a.version); code != 0 {
					return exitStatus(code)
				}
				return nil
			},
		},
		&cobra.Command{
			Use:   "mcp",
			Short: "Serve MCP over stdio, for AI agents that start a command",
			Args:  arguments(),
			RunE: func(cmd *cobra.Command, _ []string) error {
				return mcp.ServeStdio(cmd.Context(), a.in, a.out)
			},
		},
		a.importCommand(),
		a.versionCommand(),
		help,
	)
	root.InitDefaultCompletionCmd()
	finish(root)
	return root
}

// finish makes the whole tree treat wrong arguments the same way.
func finish(cmd *cobra.Command) {
	if cmd.HasSubCommands() {
		cmd.Args = cobra.ArbitraryArgs
		cmd.RunE = func(_ *cobra.Command, args []string) error {
			switch {
			case len(args) == 0:
				return &usageError{}
			case args[0] == "help":
				return showHelp(cmd, args[1:])
			}
			return unknownCommand(cmd, args[0])
		}
	} else if check := cmd.Args; check != nil {
		cmd.Args = func(cmd *cobra.Command, args []string) error {
			if err := check(cmd, args); err != nil {
				return &usageError{err.Error()}
			}
			return nil
		}
	}
	for _, child := range cmd.Commands() {
		finish(child)
	}
}

func unknownCommand(parent *cobra.Command, name string) error {
	path := strings.TrimPrefix(parent.CommandPath()+" "+name, "ticketer ")
	return &usageError{fmt.Sprintf("unknown command %q", path)}
}

func showHelp(cmd *cobra.Command, args []string) error {
	for _, name := range args {
		i := slices.IndexFunc(cmd.Commands(), func(c *cobra.Command) bool { return c.Name() == name })
		if i < 0 {
			return unknownCommand(cmd, name)
		}
		cmd = cmd.Commands()[i]
	}
	cmd.InitDefaultHelpFlag()
	return cmd.Help()
}

// arguments accepts exactly the named arguments, and no empty ones: those are
// likely a script's unset variables.
func arguments(names ...string) cobra.PositionalArgs {
	return func(_ *cobra.Command, args []string) error {
		if len(args) > len(names) {
			return fmt.Errorf("unexpected argument %q", args[len(names)])
		}
		for i, name := range names {
			if i >= len(args) || strings.TrimSpace(args[i]) == "" {
				return fmt.Errorf("missing argument <%s>", name)
			}
		}
		return nil
	}
}

// atMostOne is arguments for one that can be left out.
func atMostOne(name string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return nil
		}
		return arguments(name)(cmd, args)
	}
}

// usesAPI adds the flag of commands that use the API.
func (a *app) usesAPI(cmd *cobra.Command) *cobra.Command {
	cmd.PersistentFlags().StringVar(&a.server, "server", "", "use the server at this `address` (default: $"+serverEnv+", or the local daemon)")
	return cmd
}

// printsJSON adds --json to a command and its subcommands.
func (a *app) printsJSON(cmd *cobra.Command) *cobra.Command {
	cmd.PersistentFlags().BoolVar(&a.json, "json", false, "print JSON, as the API gives it, also for errors")
	return cmd
}

// client returns a client for the server to use: the one from the flag, then
// the environment, then the running daemon. It never starts one.
func (a *app) client(cmd *cobra.Command) (*client.Client, error) {
	address, source := a.chosenServer(cmd)
	if source == "" {
		dir, err := config.DataDir()
		if err != nil {
			return nil, err
		}
		if address, err = client.Find(dir); err != nil {
			return nil, err
		}
	}
	return a.clientAt(address, source)
}

// chosenServer is the address to use instead of the local daemon's, and what
// set it. Without one, source is empty.
func (a *app) chosenServer(cmd *cobra.Command) (address, source string) {
	if cmd.Flags().Changed("server") {
		return a.server, "--server"
	}
	if address = os.Getenv(serverEnv); address != "" {
		return address, serverEnv
	}
	return "", ""
}

func (a *app) clientAt(address, source string) (*client.Client, error) {
	c, err := client.New(address, client.WithAnswers(func(answer []byte) { a.answer = answer }))
	if err != nil {
		return nil, &usageError{source + ": " + err.Error()}
	}
	return c, nil
}

// The exit codes besides 0.
const (
	exitError       = 1
	exitUsage       = 2
	exitNotFound    = 3
	exitUnreachable = 4
)

// usageError reports a command line that makes no sense. The command's usage
// is shown with it.
type usageError struct{ message string }

func (e *usageError) Error() string { return e.message }

// exitStatus is the exit code of a command that said everything already.
type exitStatus int

func (s exitStatus) Error() string { return fmt.Sprintf("exit status %d", int(s)) }

// report explains err on stderr, and returns the exit code.
func (a *app) report(cmd *cobra.Command, args []string, err error) int {
	if err == nil {
		return 0
	}
	var (
		status      exitStatus
		usage       *usageError
		refused     *client.Error
		unreachable *client.UnreachableError
	)
	if errors.As(err, &status) {
		return int(status)
	}
	code, out := exitError, client.Error{Code: "error", Message: err.Error()}
	switch {
	case errors.As(err, &usage):
		code, out.Code = exitUsage, "usage"
		if out.Message == "" {
			out.Message = "a command is missing"
		}
		// Parsing may have stopped before the flag.
		a.json = a.json || slices.Contains(args, "--json")
	case errors.As(err, &refused):
		out = *refused
		if refused.Code == "not_found" {
			code = exitNotFound
		}
	case errors.Is(err, client.ErrNotRunning):
		code, out.Code = exitUnreachable, "unreachable"
		out.Message += `. "ticketer daemon start" starts it`
	case errors.As(err, &unreachable):
		code, out.Code = exitUnreachable, "unreachable"
	}

	switch {
	case a.json:
		writeJSONError(a.errOut, out)
	case usage != nil:
		if usage.message != "" {
			fmt.Fprintf(a.errOut, "%s\n\n", cleanText(usage.message))
		}
		fmt.Fprint(a.errOut, cmd.UsageString())
	default:
		name := "ticketer"
		if cmd.Name() == "import" {
			name += " import"
		}
		fmt.Fprintf(a.errOut, "%s: %s\n", name, cleanText(out.Message))
		if len(out.Fields) > 1 { // the message is the first one's
			for _, f := range out.Fields[1:] {
				fmt.Fprintf(a.errOut, "  %s\n", cleanLine(f.Message))
			}
		}
	}
	return code
}
