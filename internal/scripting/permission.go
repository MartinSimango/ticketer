package scripting

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// The permissions besides network:<host>.
const (
	TicketsRead   = "tickets:read"
	TicketsWrite  = "tickets:write"
	ProjectsRead  = "projects:read"
	ProjectsWrite = "projects:write"
	// AgentsStart is only for plugins: a rule is too easily written.
	AgentsStart = "agents:start"

	networkPrefix = "network:"
	// actionPrefix comes before the name of an action, for Automations.
	actionPrefix = "action:"
)

// ActionPermission is the permission to run an action of a plugin.
func ActionPermission(name string) string { return actionPrefix + name }

// NormalizePermissions checks permissions, and returns them sorted, each once
// and in one spelling, so that they can be compared as text.
func (k Kind) NormalizePermissions(list []string) ([]string, error) {
	out := make([]string, 0, len(list))
	for _, p := range list {
		switch p {
		case TicketsRead, TicketsWrite, ProjectsRead, ProjectsWrite:
		default:
			if p == AgentsStart && k.agents {
				break
			}
			if name, ok := strings.CutPrefix(p, actionPrefix); ok && k.actions {
				if err := CheckActionName(name); err != nil {
					return nil, fmt.Errorf("permission %q: %w", p, err)
				}
				break
			}
			host, ok := strings.CutPrefix(p, networkPrefix)
			if !ok {
				others := "network:<host>"
				if k.agents {
					others = AgentsStart + ", " + others
				}
				if k.actions {
					others = "action:<name>, " + others
				}
				return nil, fmt.Errorf("there is no permission %q; there are %s, %s, %s, %s and %s",
					p, TicketsRead, TicketsWrite, ProjectsRead, ProjectsWrite, others)
			}
			host, err := normalizeHost(host)
			if err != nil {
				return nil, fmt.Errorf("permission %q: %w", p, err)
			}
			p = networkPrefix + host
		}
		out = append(out, p)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// normalizeHost checks a host name or address, with or without a port.
func normalizeHost(raw string) (string, error) {
	host, port, hasPort := strings.ToLower(raw), "", false
	if i := strings.LastIndexByte(host, ':'); i >= 0 && !strings.HasSuffix(host, "]") {
		host, port, hasPort = host[:i], host[i+1:], true
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		addr, err := netip.ParseAddr(host[1 : len(host)-1])
		if err != nil || !addr.Is6() || addr.Zone() != "" {
			return "", fmt.Errorf("%q is not an IPv6 address", host)
		}
		host = "[" + addr.String() + "]"
	} else {
		valid := host != "" && len(host) <= 253
		for label := range strings.SplitSeq(host, ".") {
			valid = valid && label != "" && len(label) <= 63 && label[0] != '-' && label[len(label)-1] != '-' &&
				strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-_") == ""
		}
		if !valid {
			return "", fmt.Errorf("network takes one exact host such as api.github.com or localhost:8080, without a scheme, a path or wildcards")
		}
	}
	if hasPort {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", fmt.Errorf("%q is not a port", port)
		}
		host += ":" + strconv.FormatUint(n, 10)
	}
	return host, nil
}

// allowsNetwork reports whether the permissions cover a connection. One
// without a port covers the standard ports, 80 and 443.
func allowsNetwork(permissions []string, host string, port int) bool {
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	withPort, err := normalizeHost(host + ":" + strconv.Itoa(port))
	if err != nil {
		return false
	}
	if slices.Contains(permissions, networkPrefix+withPort) {
		return true
	}
	bare := withPort[:strings.LastIndexByte(withPort, ':')]
	return (port == 80 || port == 443) && slices.Contains(permissions, networkPrefix+bare)
}

// covers reports whether every one of the wanted permissions is granted.
func covers(granted, wanted []string) bool {
	return !slices.ContainsFunc(wanted, func(p string) bool { return !slices.Contains(granted, p) })
}
