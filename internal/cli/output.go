package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

// print writes a command's result: the API's answer with --json, and else
// what human writes.
func (a *app) print(human func(w io.Writer)) error {
	var b bytes.Buffer
	switch {
	case !a.json:
		human(&b)
	case a.outTerminal:
		b.WriteString(escapeJSON(string(a.answer)))
	default:
		b.Write(a.answer)
	}
	_, err := a.out.Write(b.Bytes())
	return err
}

// result is print for a command that doesn't use the API: with --json it
// prints v.
func (a *app) result(v any, human func(w io.Writer)) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	a.answer = append(b, '\n')
	return a.print(human)
}

// say prints one line, or the JSON.
func (a *app) say(format string, args ...any) error {
	return a.print(func(w io.Writer) { fmt.Fprintln(w, cleanLine(fmt.Sprintf(format, args...))) })
}

// table prints rows under a header, or on stderr that there are no things.
func (a *app) table(things string, header []string, rows [][]string) error {
	if len(rows) == 0 && !a.json {
		_, err := fmt.Fprintf(a.errOut, "No %s\n", things)
		return err
	}
	return a.print(func(w io.Writer) { writeRows(w, append([][]string{header}, rows...)) })
}

func writeRows(w io.Writer, rows [][]string) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, row := range rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			cells[i] = cleanLine(cell)
		}
		fmt.Fprintln(tw, strings.Join(cells, "\t"))
	}
	_ = tw.Flush() // to a buffer
}

// details prints names and values, without the empty ones, and then text.
func (a *app) details(text string, pairs ...[2]string) error {
	return a.print(func(w io.Writer) {
		var rows [][]string
		for _, p := range pairs {
			if p[1] != "" {
				rows = append(rows, []string{p[0] + ":", p[1]})
			}
		}
		writeRows(w, rows)
		if text != "" {
			fmt.Fprintf(w, "\n%s\n", strings.TrimRight(cleanText(text), "\n"))
		}
	})
}

// localTime shows one of the API's timestamps to a person.
func localTime(timestamp string) string {
	t, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		return timestamp
	}
	return t.Local().Format("2006-01-02 15:04")
}

// cleanLine makes text from the API safe to print on one line. Agents and
// scripts write it too, and escape sequences could hide or fake output.
func cleanLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		return r
	}, cleanText(s))
}

// cleanText is cleanLine for text of several lines.
func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if misleading(r) {
			return -1
		}
		return r
	}, s)
}

// misleading reports whether r controls the terminal, or the order or lines of
// text, instead of showing something. Newlines and tabs are fine.
func misleading(r rune) bool {
	return unicode.IsControl(r) && r != '\n' && r != '\t' ||
		unicode.Is(unicode.Bidi_Control, r) || r == '\u2028' || r == '\u2029'
}

// escapeJSON makes JSON safe to print, without changing what it means.
func escapeJSON(s string) string {
	var b strings.Builder
	for _, r := range s {
		if misleading(r) {
			fmt.Fprintf(&b, `\u%04x`, r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func writeJSONError(w io.Writer, e client.Error) {
	out := api.Error{Code: e.Code, Message: e.Message}
	if len(e.Fields) > 0 {
		out.Fields = &e.Fields
	}
	b, _ := json.Marshal(out)
	fmt.Fprintln(w, escapeJSON(string(b)))
}

// addYes adds --yes to a command that deletes something. The API answers a
// deletion with nothing, so with --json these print what was deleted.
func addYes(cmd *cobra.Command) {
	cmd.Flags().BoolP("yes", "y", false, "don't ask for confirmation")
}

// confirmed reports whether --yes was used. It fails if it wasn't and nobody
// can be asked.
func (a *app) confirmed(cmd *cobra.Command) (bool, error) {
	yes, _ := cmd.Flags().GetBool("yes")
	if !yes && !a.interactive {
		return false, &usageError{"there is no terminal to ask for confirmation on. Use --yes to delete without asking"}
	}
	return yes, nil
}

// confirm asks a question. Any answer but yes is an error.
func (a *app) confirm(question string) error {
	fmt.Fprintf(a.errOut, "%s [y/N] ", cleanLine(question))
	answer, err := bufio.NewReader(a.in).ReadString('\n')
	if err != nil { // Ctrl+D
		fmt.Fprintln(a.errOut)
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return errors.New("nothing was deleted")
}
