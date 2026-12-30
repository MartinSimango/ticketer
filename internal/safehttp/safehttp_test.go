//go:build unit

// Only connections to this machine are made. The refused addresses are never
// connected to, which is the point.
package safehttp_test

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/safehttp"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

const ownPort = 7331

func TestAddresses(t *testing.T) {
	c := safehttp.New(safehttp.Options{OwnPort: ownPort})
	for host, reason := range map[string]string{
		"169.254.169.254":            "link-local",
		"169.254.0.1":                "link-local",
		"[fe80::1]":                  "link-local",
		"[fe80::1%25lo0]":            "link-local",
		"[febf::1]":                  "link-local",
		"[::ffff:169.254.169.254]":   "link-local",
		"[::ffff:a9fe:a9fe]":         "link-local",
		"[64:ff9b::169.254.169.254]": "link-local",
		"[64:ff9b:1::a9fe:a9fe]":     "NAT64",
		"[2002:a9fe:a9fe::1]":        "link-local",
		"[::169.254.169.254]":        "link-local",
		"0.0.0.0":                    "unspecified",
		"0.1.2.3":                    "unspecified",
		"[::]":                       "unspecified",
		"[::ffff:0.0.0.0]":           "unspecified",
		"[64:ff9b::]":                "unspecified",
		"224.0.0.1":                  "multicast",
		"255.255.255.255":            "broadcast",
		"[ff02::1]":                  "multicast",
		"[::ffff:224.0.0.1]":         "multicast",
		"[fd00:ec2::254]":            "metadata",
		"[fd20:ce::254]":             "metadata",
		"100.100.100.200":            "metadata",
		"168.63.129.16":              "metadata",
		"[64:ff9b::100.100.100.200]": "metadata",
		"127.0.0.1:7331":             "Ticketer itself",
		"127.0.0.2:7331":             "Ticketer itself",
		"[::1]:7331":                 "Ticketer itself",
		"[::ffff:127.0.0.1]:7331":    "Ticketer itself",
		"[64:ff9b::127.0.0.1]:7331":  "Ticketer itself",
	} {
		t.Run(host, func(t *testing.T) {
			var blocked *safehttp.BlockedError
			require.ErrorAs(t, c.CheckURL("http://"+host), &blocked)
			assert.Contains(t, blocked.Error(), reason)
			_, err := c.Do(t.Context(), "POST", "https://"+host+"/x", nil, nil)
			require.ErrorAs(t, err, &blocked, "also when connecting")
			assert.Contains(t, blocked.Error(), reason)
		})
	}
	for _, host := range []string{
		"127.0.0.1", "127.0.0.1:80", "[::1]:8080", "10.0.0.1:7331", "172.16.0.1", "192.168.1.1", "[fd12::1]",
		"93.184.216.34", "[2606:4700::1]", "[64:ff9b::8.8.8.8]", "example.com", "localhost",
	} {
		assert.NoError(t, c.CheckURL("http://"+host), host)
	}
}

func TestURLs(t *testing.T) {
	c := safehttp.New(safehttp.Options{})
	for raw, want := range map[string]string{
		"":                        "http:// or https://",
		"example.com/x":           "http:// or https://",
		"file:///etc/passwd":      "http:// or https://",
		"ftp://example.com":       "http:// or https://",
		"http://":                 "no host",
		"http://:80":              "no host",
		"http://ada:pw@localhost": "username or password",
		"http://ada:p%w@x":        "not a valid URL",
		"http://a b":              "not a valid URL",
	} {
		assert.ErrorContains(t, c.CheckURL(raw), want, raw)
		_, err := c.Do(t.Context(), "GET", raw, nil, nil)
		assert.ErrorContains(t, err, want, raw)
		assert.NotContains(t, err.Error(), "p%w")
	}
}

func TestHostPort(t *testing.T) {
	for raw, want := range map[string]string{
		"http://example.com":            "example.com 80",
		"HTTPS://Example.com/x?y=:1":    "Example.com 443",
		"http://example.com:/":          "example.com 80",
		"https://example.com:08443":     "example.com 8443",
		"http://[::1]:7331":             "::1 7331",
		"http://[fe80::1%25en0]":        "fe80::1%en0 80",
		"http://example.com:80#@x.test": "example.com 80",
	} {
		host, port, err := safehttp.HostPort(raw)
		require.NoError(t, err, raw)
		assert.Equal(t, want, host+" "+strconv.Itoa(port), raw)
	}
	for _, raw := range []string{"http://example.com:0", "http://example.com:65536", "http://example.com:x", "http://a@example.com", "example.com:80"} {
		_, _, err := safehttp.HostPort(raw)
		assert.Error(t, err, raw)
	}
}

// dns answers every query for an A record with ip, and other queries with
// nothing, as a resolver.
func dns(t *testing.T, ip string) *net.Resolver {
	t.Helper()
	server, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = server.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := server.ReadFrom(buf)
			if err != nil {
				return
			}
			end := 12 // past the header
			for end < n && buf[end] != 0 {
				end += int(buf[end]) + 1
			}
			end += 5 // the final zero, the type and the class
			if end > n {
				continue
			}
			isA := binary.BigEndian.Uint16(buf[end-4:]) == 1
			reply := append([]byte{}, buf[:end]...)
			copy(reply[2:], []byte{0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}) // a response with one question
			if isA {
				reply[7] = 1                                                  // and one answer:
				reply = append(reply, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4) // for the name asked for
				reply = append(reply, net.ParseIP(ip).To4()...)
			}
			_, _ = server.WriteTo(reply, from)
		}
	}()
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "udp", server.LocalAddr().String())
	}}
}

func TestNames(t *testing.T) {
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, r.Host) }))
	defer receiver.Close()
	_, port, _ := net.SplitHostPort(receiver.Listener.Addr().String())

	t.Run("that resolve to a refused address are refused", func(t *testing.T) {
		c := safehttp.New(safehttp.Options{Resolver: dns(t, "169.254.169.254")})
		require.NoError(t, c.CheckURL("http://metadata.example.com/"), "the name looks fine")
		_, err := c.Do(t.Context(), "GET", "http://metadata.example.com/latest/meta-data", nil, nil)
		var blocked *safehttp.BlockedError
		require.ErrorAs(t, err, &blocked)
		assert.Equal(t, "169.254.169.254", blocked.Addr.String())
	})
	t.Run("that resolve to the daemon are refused", func(t *testing.T) {
		own, _ := strconv.Atoi(port)
		c := safehttp.New(safehttp.Options{Resolver: dns(t, "127.0.0.1"), OwnPort: own})
		_, err := c.Do(t.Context(), "GET", "http://rebind.example.com:"+port, nil, nil)
		var blocked *safehttp.BlockedError
		require.ErrorAs(t, err, &blocked)
	})
	t.Run("that resolve to another address work", func(t *testing.T) {
		c := safehttp.New(safehttp.Options{Resolver: dns(t, "127.0.0.1")})
		res, err := c.Do(t.Context(), "GET", "http://local.example.com:"+port, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, "local.example.com:"+port, string(res.Body))
	})
}

func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL
}

func TestDo(t *testing.T) {
	t.Run("sends the method, headers and body", func(t *testing.T) {
		url := serve(t, func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			w.Header().Set("X-Got", r.Method+" "+r.Header.Get("X-Test")+" "+string(b))
			w.WriteHeader(http.StatusTeapot)
			_, _ = io.WriteString(w, "short and stout")
		})
		header := http.Header{"X-Test": {"a"}}
		res, err := safehttp.New(safehttp.Options{}).Do(t.Context(), "PUT", url, header, []byte("body"))
		require.NoError(t, err)
		assert.Equal(t, 418, res.Status)
		assert.Equal(t, "PUT a body", res.Header.Get("X-Got"))
		assert.Equal(t, "short and stout", string(res.Body))
		assert.False(t, res.Truncated)
		assert.Equal(t, http.Header{"X-Test": {"a"}}, header, "unchanged")
	})
	t.Run("follows no redirects", func(t *testing.T) {
		var hits int
		var url string
		url = serve(t, func(w http.ResponseWriter, r *http.Request) {
			hits++
			http.Redirect(w, r, url+"/next", http.StatusTemporaryRedirect)
		})
		res, err := safehttp.New(safehttp.Options{}).Do(t.Context(), "POST", url, nil, []byte("x"))
		require.NoError(t, err)
		assert.Equal(t, 307, res.Status)
		assert.Equal(t, 1, hits)
	})
	t.Run("ignores proxies from the environment", func(t *testing.T) {
		t.Setenv("HTTP_PROXY", serve(t, func(http.ResponseWriter, *http.Request) { t.Error("used the proxy") }))
		c := safehttp.New(safehttp.Options{Resolver: dns(t, "127.0.0.1")})
		target := serve(t, func(http.ResponseWriter, *http.Request) {})
		u, _ := url.Parse(target)
		res, err := c.Do(t.Context(), "GET", "http://not-loopback.example.com:"+u.Port(), nil, nil)
		require.NoError(t, err)
		assert.Equal(t, 200, res.Status)
	})
	t.Run("reads only the start of a long body", func(t *testing.T) {
		url := serve(t, func(w http.ResponseWriter, r *http.Request) {
			for r.Context().Err() == nil {
				if _, err := io.WriteString(w, strings.Repeat("x", 1000)); err != nil {
					return
				}
			}
		})
		res, err := safehttp.New(safehttp.Options{MaxBody: 1500}).Do(t.Context(), "GET", url, nil, nil)
		require.NoError(t, err)
		assert.Len(t, res.Body, 1500)
		assert.True(t, res.Truncated)
	})
	t.Run("does not wait for the end of a switched connection", func(t *testing.T) {
		url := serve(t, func(w http.ResponseWriter, r *http.Request) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if !assert.NoError(t, err) {
				return
			}
			defer conn.Close()
			_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: x\r\nConnection: Upgrade\r\n\r\n")
			_, _ = io.Copy(io.Discard, conn) // until the client closes it
		})
		res, err := safehttp.New(safehttp.Options{}).Do(t.Context(), "GET", url, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, 101, res.Status)
	})
}

func TestTimeouts(t *testing.T) {
	c := safehttp.New(safehttp.Options{Timeout: 100 * time.Millisecond})
	silent := func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

	t.Run("no answer", func(t *testing.T) {
		_, err := c.Do(t.Context(), "GET", serve(t, silent)+"/private", nil, nil)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		assert.EqualError(t, err, "no answer within 100ms: context deadline exceeded")
	})
	t.Run("a body that doesn't end", func(t *testing.T) {
		res, err := c.Do(t.Context(), "GET", serve(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "start")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}), nil, nil)
		require.NoError(t, err)
		assert.Equal(t, "start", string(res.Body))
		assert.True(t, res.Truncated)
	})
	t.Run("connected but not even a server", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		defer l.Close()
		_, err = c.Do(t.Context(), "GET", "http://"+l.Addr().String(), nil, nil)
		assert.ErrorIs(t, err, context.DeadlineExceeded)
	})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(20*time.Millisecond, cancel)
		_, err := safehttp.New(safehttp.Options{}).Do(ctx, "GET", serve(t, silent), nil, nil)
		assert.ErrorIs(t, err, context.Canceled)
	})
	t.Run("refused, without the URL in the error", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		l.Close()
		_, err = c.Do(t.Context(), "GET", "http://"+l.Addr().String()+"/private", nil, nil)
		assert.ErrorContains(t, err, testsupport.Refused)
		assert.NotContains(t, err.Error(), "private")
	})
}
