//go:build unit

package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/testsupport"
)

// result is what a command did.
type result struct {
	code        int
	out, errOut string
}

// onTerminal runs a command as if a person ran it in a terminal and typed input.
func onTerminal(input string, args ...string) result {
	var out, errOut bytes.Buffer
	in := strings.NewReader(input)
	a := &app{version: "test", in: in, out: &out, errOut: &errOut, outTerminal: true, interactive: true,
		readHidden: func() (string, error) { return readLine(in) }}
	return result{a.run(args), out.String(), errOut.String()}
}

const nasty = `\u001b[2Jevil\r\u009b1m\u202e\ntitle`

// fakeAPI has the project WEB with a ticket that tries to mislead the reader.
// It returns the requests it got, besides reads.
func fakeAPI(t *testing.T) *[]string {
	t.Helper()
	const ticket = `{"id":"WEB-001","title":"` + nasty + `","description":"one\r\n\u001b]0;x\u0007\ttwo\n","status":"todo","labels":["` + nasty + `"]}`
	var writes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writes = append(writes, r.Method+" "+r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		switch r.URL.Path {
		case "/api/v1/tickets":
			_, _ = io.WriteString(w, "["+ticket+"]\n")
		case "/api/v1/tickets/WEB-001":
			// As Go writes it: only the first of these is escaped in JSON.
			_, _ = io.WriteString(w, strings.NewReplacer(`\u009b`, "\u009b", `\u202e`, "\u202e").Replace(ticket)+"\n")
		case "/api/v1/projects/WEB":
			_, _ = io.WriteString(w, `{"id":"PROJ-1","key":"WEB","name":"Web"}`+"\n")
		case "/api/v1/projects/WEB/columns":
			_, _ = io.WriteString(w, `[{"slug":"todo","name":"Todo","new":1},{"slug":"done","name":"Done"}]`+"\n")
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":"not_found","message":"`+nasty+`"}`)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv(serverEnv, srv.URL)
	return &writes
}

func TestOutput_IsSafeToPrint(t *testing.T) {
	fakeAPI(t)
	for name, r := range map[string]result{
		"list":    onTerminal("", "ticket", "list"),
		"show":    onTerminal("", "ticket", "show", "WEB-001"),
		"delete":  onTerminal("n\n", "ticket", "delete", "WEB-001"),
		"error":   onTerminal("", "ticket", "show", "NO-1"),
		"JSON":    onTerminal("", "ticket", "show", "WEB-001", "--json"),
		"usage":   onTerminal("", "ticket", "\x1b[2J\u009b"),
		"suggest": onTerminal("", "__complete", "ticket", "show", ""),
	} {
		t.Run(name, func(t *testing.T) {
			assert.NotRegexp(t, "[\x00-\x08\x0b-\x1f\x7f\u0080-\u009f\u202e]", r.out+r.errOut)
		})
	}

	r := onTerminal("", "ticket", "list")
	assert.Equal(t, 2, strings.Count(r.out, "\n"), "a header and one row")
	assert.Contains(t, r.out, "[2Jevil1m title")
	r = onTerminal("", "ticket", "show", "WEB-001")
	assert.True(t, strings.HasSuffix(r.out, "\n\none\n]0;x\ttwo\n"), "%q", r.out)

	var got struct{ Title string }
	r = onTerminal("", "ticket", "show", "WEB-001", "--json")
	require.NoError(t, json.Unmarshal([]byte(r.out), &got))
	assert.Equal(t, "\x1b[2Jevil\r\u009b1m\u202e\ntitle", got.Title, "JSON means the same")
}

func TestDelete_Asks(t *testing.T) {
	for _, tc := range []struct {
		input, question, write string
		args                   []string
	}{
		{"y\n", "Delete WEB-001: ", "DELETE /api/v1/tickets/WEB-001", []string{"ticket", "delete", "WEB-001"}},
		{"YES\n", "Delete project WEB: Web, and its 1 ticket(s)? [y/N] ", "DELETE /api/v1/projects/PROJ-1", []string{"project", "delete", "WEB"}},
		{"y", "Delete column todo: Todo? [y/N] ", "DELETE /api/v1/projects/WEB/columns/todo", []string{"column", "delete", "WEB", "todo"}},
		{"y", "Delete column todo: Todo, and move its tickets to done? ", "DELETE /api/v1/projects/WEB/columns/todo", []string{"column", "delete", "WEB", "todo", "--move-to", "done"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			writes := fakeAPI(t)
			for _, no := range []string{"n\n", "\n", "", "yep\n"} {
				r := onTerminal(no, tc.args...)
				assert.Equal(t, exitError, r.code)
				assert.Contains(t, r.errOut, tc.question)
				assert.Contains(t, r.errOut, "nothing was deleted")
				assert.Empty(t, r.out)
			}
			assert.Empty(t, *writes)

			r := onTerminal(tc.input, tc.args...)
			assert.Zero(t, r.code, r.errOut)
			assert.Contains(t, r.out, "Deleted ")
			r = onTerminal("", append(slices.Clone(tc.args), "--yes")...)
			assert.Zero(t, r.code)
			assert.Empty(t, r.errOut)
			assert.Equal(t, []string{tc.write, tc.write}, *writes)
		})
	}
}

func TestDelete_JSONIsWhatWasDeleted(t *testing.T) {
	fakeAPI(t)
	r := onTerminal("y\n", "project", "delete", "WEB", "--json")
	assert.Equal(t, `{"id":"PROJ-1","key":"WEB","name":"Web"}`+"\n", r.out)
	r = onTerminal("", "column", "delete", "WEB", "todo", "--json", "-y")
	assert.Equal(t, `{"slug":"todo","name":"Todo","new":1}`+"\n", r.out)
}

func TestReport_OtherFieldsToo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"code":"validation_failed","message":"bad type","fields":[{"field":"type","message":"bad type"},{"field":"priority","message":"bad priority"}]}`)
	}))
	defer srv.Close()
	r := onTerminal("", "ticket", "create", "WEB", "x", "--server", srv.URL)
	assert.Equal(t, result{exitError, "", "ticketer: bad type\n  bad priority\n"}, r)
}

func TestReadText(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"text": "# Ünï\n\n\tcode\n", "binary": "\xff\xfe"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	a := &app{in: strings.NewReader("in\n")}
	text, err := a.readText(filepath.Join(dir, "text"))
	require.NoError(t, err)
	assert.Equal(t, "# Ünï\n\n\tcode\n", text)
	text, err = a.readText("-")
	require.NoError(t, err)
	assert.Equal(t, "in\n", text)
	_, err = a.readText(filepath.Join(dir, "binary"))
	assert.ErrorContains(t, err, "UTF-8")
	_, err = a.readText(filepath.Join(dir, "missing"))
	assert.ErrorContains(t, err, testsupport.NoFile)
}

func TestCompletion_DoesntHang(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	t.Setenv(serverEnv, srv.URL)
	began := time.Now()
	r := onTerminal("", "__complete", "ticket", "show", "")
	assert.Less(t, time.Since(began), 5*time.Second)
	assert.Equal(t, ":36\n", r.out, "no suggestions, no files, in this order")
}

// Every command must explain itself, and complete something other than files.
func TestCommands_AreComplete(t *testing.T) {
	var check func(cmd *cobra.Command)
	check = func(cmd *cobra.Command) {
		t.Run(cmd.CommandPath(), func(t *testing.T) {
			assert.NotEmpty(t, cmd.Short)
			if cmd.HasSubCommands() || cmd.Name() == "help" {
				return
			}
			assert.NotNil(t, cmd.Args, "it has to check its arguments")
			if cmd.InheritedFlags().Lookup("server") != nil {
				assert.NotNil(t, cmd.ValidArgsFunction)
				assert.NotNil(t, cmd.InheritedFlags().Lookup("json"))
			}
		})
		for _, child := range cmd.Commands() {
			check(child)
		}
	}
	check((&app{}).root())
}
