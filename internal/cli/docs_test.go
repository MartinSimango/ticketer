//go:build unit

package cli

import (
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "write docs/cli.md")

// TestCommandReference checks that docs/cli.md says what the help says.
func TestCommandReference(t *testing.T) {
	const file = "../../docs/cli.md"
	want := commandReference(t, (&app{}).root())
	if *update {
		require.NoError(t, os.WriteFile(file, []byte(want), 0o644))
	}
	got, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.Equal(t, want, string(got), `"make generate" writes docs/cli.md again`)
}

const referenceStart = `# CLI Commands

<!-- Made from the help of the commands by "make generate". Don't edit it. -->

Every ` + "`ticketer`" + ` command and its flags. ` + "`ticketer help <command>`" + ` shows the same in the
terminal. Most commands need [the daemon](daemon.md) to run.
`

const referenceEnd = `
## Global Options

Commands that read or change the board accept these.

| Flag | Description |
|------|-------------|
| ` + "`--json`" + ` | Print JSON, as the [HTTP API](http-api.md) gives it. Errors go to stderr as ` + "`{\"code\", \"message\", \"fields\"}`" + `. |
| ` + "`--server <address>`" + ` | Use the server at this address. Defaults to ` + "`$TICKETER_SERVER`" + `, or the local daemon. |
| ` + "`-h, --help`" + ` | Show the help of the command. Every command has it. |

## Exit Codes

| Code | Meaning |
|------|---------|
| ` + "`0`" + ` | All is well |
| ` + "`1`" + ` | An error |
| ` + "`2`" + ` | A wrong command line, or a delete in a script without ` + "`--yes`" + ` |
| ` + "`3`" + ` | Something doesn't exist |
| ` + "`4`" + ` | The daemon can't be reached |
`

// commandReference is docs/cli.md: a section for each group of commands.
func commandReference(t *testing.T, root *cobra.Command) string {
	sections := []struct {
		title, more string
		commands    []string
	}{
		{"Board", "", []string{"open", "tui"}},
		{"Tickets", "", []string{"ticket", "label"}},
		{"Questions", "See [Questions](questions.md). `ticketer ticket answer` answers them.", []string{"questions"}},
		{"Agents", "See [Start an Agent from a Ticket](start-agent.md).", []string{"agent", "usage"}},
		{"Projects", "", []string{"project"}},
		{"Columns", "", []string{"column"}},
		{"Sources", "See [Sources](sources.md).", []string{"source"}},
		{"Automations", "See [Automation Rules](automations.md).", []string{"automation"}},
		{"Plugins", "See [Lua Plugins](lua.md).", []string{"plugin", "run"}},
		{"Webhooks", "See [Webhooks](webhooks.md).", []string{"webhook"}},
		{"Daemon", "See [The Daemon](daemon.md).", []string{"daemon", "serve"}},
		{"Other", "", []string{"mcp", "link", "import", "completion", "version"}},
	}
	left := map[string]*cobra.Command{}
	for _, c := range root.Commands() {
		if c.Name() != "help" {
			left[c.Name()] = c
		}
	}
	var out strings.Builder
	out.WriteString(referenceStart)
	for _, s := range sections {
		fmt.Fprintf(&out, "\n## %s\n", s.title)
		var intro []string
		var entries strings.Builder
		for _, name := range s.commands {
			cmd := left[name]
			require.NotNil(t, cmd, "there is no command %q", name)
			delete(left, name)
			switch {
			case name == "completion": // its subcommands are Cobra's, with long texts
				entries.WriteString(completionReference)
			case cmd.HasSubCommands():
				if cmd.Long != "" {
					intro = append(intro, prose(cmd.Long))
				}
				for _, c := range cmd.Commands() {
					describe(&entries, c)
				}
			default:
				describe(&entries, cmd)
			}
		}
		if s.more != "" {
			intro = append(intro, s.more)
		}
		if len(intro) > 0 {
			fmt.Fprintf(&out, "\n%s\n", strings.Join(intro, " "))
		}
		out.WriteString(entries.String())
	}
	assert.Empty(t, left, "commands without a section")
	out.WriteString(referenceEnd)
	return out.String()
}

const completionReference = `
### ` + "`ticketer completion <shell>`" + `

Print a script that completes commands, ticket ids, projects and columns in bash, zsh, fish or
PowerShell. ` + "`ticketer completion zsh -h`" + ` says how to load it.
`

func describe(out *strings.Builder, cmd *cobra.Command) {
	use := cmd.CommandPath() + strings.TrimPrefix(cmd.Use, cmd.Name())
	text := cmd.Long
	if text == "" {
		text = cmd.Short
	}
	fmt.Fprintf(out, "\n### `%s`\n\n%s\n", use, prose(text))

	var rows []string
	cmd.LocalNonPersistentFlags().VisitAll(func(f *pflag.Flag) { rows = append(rows, row(f)) })
	cmd.PersistentFlags().VisitAll(func(f *pflag.Flag) { rows = append(rows, row(f)) })
	if len(rows) > 0 {
		fmt.Fprintf(out, "\n| Flag | Description |\n|------|-------------|\n%s", strings.Join(rows, ""))
	}
	if cmd.Example != "" {
		lines := strings.Split(cmd.Example, "\n")
		for i, line := range lines {
			lines[i] = strings.TrimPrefix(line, "  ")
		}
		fmt.Fprintf(out, "\n```bash\n%s\n```\n", strings.Join(lines, "\n"))
	}
}

func row(f *pflag.Flag) string {
	value, text := pflag.UnquoteUsage(f)
	name := "--" + f.Name
	if f.Shorthand != "" {
		name = "-" + f.Shorthand + ", " + name
	}
	switch {
	case value == "":
	case value == "string":
		name += " <" + f.Name + ">"
	case f.Value.Type() == "int":
		name += " <number>"
	default:
		name += " <" + value + ">"
	}
	if value == "string" { // it takes one of a few words
		text = choice.ReplaceAllString(text, "`$0`")
	}
	return fmt.Sprintf("| `%s` | %s |\n", name, strings.ReplaceAll(prose(text), "|", `\|`))
}

// code is what is typed as it is: flags, paths, variables and permissions.
var code = regexp.MustCompile(`--[a-z][a-z-]*(=\w+)?|~?/?[\w.]*/[\w./]*\w/?|\b(plugins|automations)/|~/\.\w+|\$[A-Z_]+|'\*'|\w+:(read|write|<\w+>)|\b\w+_\w+\b|"\w+: \w+"|\w+\.db|ticket\.moved|\B-\B`)

var choice = regexp.MustCompile(`\b(story|task|bug|epic|low|medium|high|urgent|pending|running|retrying|succeeded|failed|cancelled)\b`)

// prose is a text of the help as Markdown: one line, which ends a sentence.
func prose(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	text = code.ReplaceAllStringFunc(text, func(s string) string { return "`" + strings.Trim(s, `'"`) + "`" })
	text = strings.ToUpper(text[:1]) + text[1:]
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text
}
