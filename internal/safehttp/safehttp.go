// Package safehttp sends HTTP requests to addresses that users and scripts
// choose. It is for a local tool, so loopback and private networks are
// allowed, but not the places where a request could do harm unseen: link-local
// and cloud metadata addresses, and the daemon's own API, which has no
// authentication.
package safehttp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime"
	"strconv"
	"syscall"
	"time"
)

// Options configures a Client. Zero values mean the defaults.
type Options struct {
	// OwnPort is the daemon's port. It is refused on every loopback address.
	OwnPort int
	// ConnectTimeout is for looking up the name and connecting: 5s.
	ConnectTimeout time.Duration
	// Timeout is for the whole exchange, up to the end of the response: 10s.
	Timeout time.Duration
	// MaxBody is how many bytes of a response's body are read: 64 KiB.
	MaxBody int64
	// Resolver looks up names. The system's if nil.
	Resolver *net.Resolver
}

// Client sends requests. It checks the address it is about to connect to, not
// just the name in the URL, so a name that resolves to a refused address
// doesn't get through. It follows no redirects, and ignores HTTP_PROXY and the
// like: with a proxy, it couldn't check the address.
type Client struct {
	opts Options
	http *http.Client
}

// Response is an HTTP response.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
	// Truncated says that Body isn't all of it: it was too long, or broke
	// off.
	Truncated bool
}

// BlockedError says that a request was refused because of its address.
type BlockedError struct {
	Addr   netip.Addr
	Reason string
}

func (e *BlockedError) Error() string {
	return fmt.Sprintf("requests to %s are not allowed: it is %s", e.Addr, e.Reason)
}

// New builds a Client.
func New(o Options) *Client {
	if o.ConnectTimeout == 0 {
		o.ConnectTimeout = 5 * time.Second
	}
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Second
	}
	if o.MaxBody == 0 {
		o.MaxBody = 64 << 10
	}
	c := &Client{opts: o}
	dialer := &net.Dialer{
		Timeout:  o.ConnectTimeout,
		Resolver: o.Resolver,
		// Called with the numeric address, right before each connection.
		Control: func(_, address string, _ syscall.RawConn) error {
			addr, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			return c.check(addr.Addr(), int(addr.Port()))
		},
	}
	dial := dialer.DialContext
	if runtime.GOOS == "windows" {
		// There, Control is given 127.0.0.1 for the unspecified address.
		dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			if addr, err := netip.ParseAddrPort(address); err == nil {
				if err := c.check(addr.Addr(), int(addr.Port())); err != nil {
					return nil, err
				}
			}
			return dialer.DialContext(ctx, network, address)
		}
	}
	c.http = &http.Client{
		Transport: &http.Transport{
			Proxy:                  nil,
			DialContext:            dial,
			TLSHandshakeTimeout:    o.ConnectTimeout,
			DisableKeepAlives:      true, // requests are few, and an idle connection may be dead
			DisableCompression:     true, // so MaxBody is what comes over the network
			MaxResponseHeaderBytes: 64 << 10,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return c
}

// CheckURL reports why a request to raw would be refused, as far as that can
// be told without looking up its host.
func (c *Client) CheckURL(raw string) error {
	host, port, err := HostPort(raw)
	if err != nil {
		return err
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return nil // a name
	}
	return c.check(addr, port)
}

// HostPort returns where a request to raw goes: the host as it is written
// there, but without the brackets of an IPv6 address, and the port.
func HostPort(raw string) (host string, port int, err error) {
	u, err := parse(raw)
	if err != nil {
		return "", 0, err
	}
	port = map[string]int{"http": 80, "https": 443}[u.Scheme]
	if u.Port() != "" {
		n, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || n == 0 {
			return "", 0, errors.New("the URL's port is not valid")
		}
		port = int(n)
	}
	return u.Hostname(), port, nil
}

// parse never puts the URL in its errors, since it may hold a password.
func parse(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return nil, errors.New("not a valid URL")
	case u.Scheme != "http" && u.Scheme != "https":
		return nil, errors.New("the URL must start with http:// or https://")
	case u.Hostname() == "":
		return nil, errors.New("the URL has no host")
	case u.User != nil:
		return nil, errors.New("the URL must not contain a username or password")
	}
	return u, nil
}

// Do sends a request with the given headers and body. Any status is a
// Response, also a redirect. An error means that there was none; it never
// contains the URL's path, the headers or the body. It is a *BlockedError if
// the address is refused, and context.DeadlineExceeded after the timeout.
func (c *Client) Do(ctx context.Context, method, rawURL string, header http.Header, body []byte) (*Response, error) {
	if _, err := parse(rawURL); err != nil {
		return nil, err
	}
	limited, cancel := context.WithTimeout(ctx, c.opts.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(limited, method, rawURL, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("not a valid request")
	}
	if header != nil {
		req.Header = header.Clone()
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() == nil && limited.Err() != nil {
			return nil, fmt.Errorf("no answer within %s: %w", c.opts.Timeout, context.DeadlineExceeded)
		}
		if e, ok := errors.AsType[*url.Error](err); ok {
			err = e.Err // without the URL
		}
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	out := &Response{Status: res.StatusCode, Header: res.Header}
	if res.StatusCode == http.StatusSwitchingProtocols {
		return out, nil // its body is the connection, which has no timeout
	}
	out.Body, err = io.ReadAll(io.LimitReader(res.Body, c.opts.MaxBody+1))
	if err != nil {
		out.Truncated = true // the status is what counts
	}
	if int64(len(out.Body)) > c.opts.MaxBody {
		out.Body, out.Truncated = out.Body[:c.opts.MaxBody], true
	}
	return out, nil
}

// metadata are cloud metadata services outside the link-local ranges.
var metadata = []netip.Prefix{
	netip.MustParsePrefix("fd00:ec2::/32"),      // AWS
	netip.MustParsePrefix("fd20:ce::254/128"),   // Google Cloud
	netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud
	netip.MustParsePrefix("168.63.129.16/32"),   // Azure
	netip.MustParsePrefix("192.0.0.192/32"),     // Oracle Cloud
}

var (
	thisNetwork = netip.MustParsePrefix("0.0.0.0/8")
	broadcast   = netip.MustParseAddr("255.255.255.255")
	localNAT64  = netip.MustParsePrefix("64:ff9b:1::/48")
	// embedding are the IPv6 ranges that lead to the IPv4 address starting at
	// the given byte.
	embedding = []struct {
		prefix netip.Prefix
		at     int
	}{
		{netip.MustParsePrefix("64:ff9b::/96"), 12}, // NAT64
		{netip.MustParsePrefix("2002::/16"), 2},     // 6to4
		{netip.MustParsePrefix("::/96"), 12},        // IPv4-compatible
	}
)

// check returns a *BlockedError if connections to addr are refused.
func (c *Client) check(addr netip.Addr, port int) error {
	blocked := func(reason string) error { return &BlockedError{Addr: addr, Reason: reason} }
	ip := addr.Unmap().WithZone("")
	switch {
	case ip.IsUnspecified() || thisNetwork.Contains(ip):
		return blocked("an unspecified address")
	case ip.IsLinkLocalUnicast():
		return blocked("a link-local address")
	case ip.IsMulticast() || ip == broadcast:
		return blocked("a multicast or broadcast address")
	case localNAT64.Contains(ip): // where it puts the IPv4 address varies
		return blocked("a NAT64 address")
	case ip.IsLoopback():
		if c.opts.OwnPort != 0 && port == c.opts.OwnPort {
			return blocked("Ticketer itself")
		}
		return nil
	}
	for _, p := range metadata {
		if p.Contains(ip) {
			return blocked("a cloud metadata address")
		}
	}
	for _, e := range embedding {
		if e.prefix.Contains(ip) {
			b := ip.As16()
			if err := c.check(netip.AddrFrom4([4]byte(b[e.at:e.at+4])), port); err != nil {
				return blocked(err.(*BlockedError).Reason)
			}
		}
	}
	return nil
}
