package cli

import (
	"fmt"
	"io"
	"os/signal"
	"regexp"
	"slices"
	"strconv"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/config"
	"github.com/MartinSimango/ticketer/internal/daemon"
)

const upgradeURL = "https://martinsimango.github.io/ticketer/installation#upgrade"

func (a *app) versionCommand() *cobra.Command {
	return a.printsJSON(a.usesAPI(&cobra.Command{
		Use:   "version",
		Short: "Show the versions of this command and of the daemon",
		Long: "Show the versions of this command and of the daemon. They differ if the daemon has\n" +
			"been running since before an upgrade. For scripts, --version instead of a command\n" +
			"prints only the version of this command.",
		Args:              arguments(),
		ValidArgsFunction: completeArgs(),
		RunE:              a.showVersion,
	}))
}

// versionJSON is what version prints with --json. The names are those of
// daemonJSON.
type versionJSON struct {
	CLIVersion string        `json:"cli_version"`
	Daemon     daemonVersion `json:"daemon"`
}

type daemonVersion struct {
	State   string `json:"state"` // running, not_answering or stopped
	URL     string `json:"url,omitempty"`
	PID     int    `json:"pid,omitempty"`
	Version string `json:"version,omitempty"`
}

// showVersion never fails because of the daemon: the version of the command is
// known without it.
func (a *app) showVersion(cmd *cobra.Command, _ []string) error {
	ctx, cancel := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	var d daemonVersion
	var local daemon.Status // stays empty for a server that was chosen
	if address, source := a.chosenServer(cmd); source != "" {
		c, err := a.clientAt(address, source)
		if err != nil {
			return err
		}
		d = daemonVersion{State: "not_answering", URL: c.URL()}
		if h := daemon.HealthAt(ctx, c.URL()); h != nil {
			d.State, d.PID, d.Version = "running", h.Pid, h.Version
		}
	} else {
		dir, err := config.DataDir()
		if err != nil {
			return err
		}
		m, err := daemon.New(dir)
		if err != nil {
			return err
		}
		if local, err = m.Status(ctx); err != nil {
			return err
		}
		d.State = daemonState(local)
		if i := local.Daemon; i != nil {
			d.URL, d.PID, d.Version = i.URL, i.PID, i.Version
		}
	}

	return a.result(versionJSON{a.version, d}, func(w io.Writer) {
		writeRows(w, [][]string{{"Command:", a.version}, {"Daemon:", d.String()}})
		a.versionHint(w, local)
	})
}

func (d daemonVersion) String() string {
	version := d.Version
	if version == "" {
		version = "unknown version"
	}
	switch d.State {
	case "stopped":
		return "not running"
	case "not_answering":
		if d.PID == 0 {
			return "not answering at " + d.URL
		}
		return fmt.Sprintf("%s, not answering at %s (pid %d)", version, d.URL, d.PID)
	}
	return fmt.Sprintf("%s, at %s (pid %d)", version, d.URL, d.PID)
}

// versionHint says how to give the local daemon and this command the same
// version, if they differ.
func (a *app) versionHint(w io.Writer, s daemon.Status) {
	switch {
	case s.Daemon == nil || s.Daemon.Version == a.version:
	case older(a.version, s.Daemon.Version):
		// An older daemon may not know the database of the newer one.
		fmt.Fprintf(w, "\nThis command (%s) is older than the daemon. To upgrade it: %s\n", cleanLine(a.version), upgradeURL)
	case s.OtherProgram:
		fmt.Fprint(w, "\nAnother copy of ticketer, with another version, starts at login. To start this one instead: ticketer daemon install\n")
	default:
		fmt.Fprint(w, "\nThe daemon runs another version than this command. To change that: ticketer daemon restart\n")
	}
}

var versionNumbers = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)

// older reports whether version a is certainly older than b. Those of builds
// between two releases can't always be compared.
func older(a, b string) bool {
	numbers := func(version string) (out []int) {
		if m := versionNumbers.FindStringSubmatch(version); m != nil {
			for _, s := range m[1:] {
				n, _ := strconv.Atoi(s)
				out = append(out, n)
			}
		}
		return out
	}
	x, y := numbers(a), numbers(b)
	return x != nil && y != nil && slices.Compare(x, y) < 0
}
