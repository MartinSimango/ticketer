package webhooks

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/MartinSimango/ticketer/internal/db"
	"github.com/MartinSimango/ticketer/internal/safehttp"
)

// maxLoggedBody is how much of a response's body the delivery log keeps, in
// bytes. The spec mentions it.
const maxLoggedBody = 1 << 10

// result is what came of a request.
type result struct {
	status     int    // 0 if no response came
	problem    string // "" for a success
	body       string // for the delivery log
	retry      bool   // whether trying again can help
	retryAfter time.Duration
}

// send makes one request.
func (s *Sender) send(ctx context.Context, w db.Webhook, d db.WebhookDelivery, now time.Time) result {
	custom, err := Headers(w)
	if err != nil {
		return result{problem: err.Error()}
	}
	header := http.Header{}
	for name, value := range custom {
		header.Set(name, value)
	}
	timestamp := strconv.FormatInt(now.Unix(), 10)
	header.Set("Content-Type", "application/json")
	header.Set("User-Agent", s.userAgent)
	header.Set("X-Ticketer-Event", d.EventType)
	header.Set("X-Ticketer-Event-Id", d.EventID)
	header.Set("X-Ticketer-Delivery", strconv.FormatInt(d.ID, 10))
	header.Set("X-Ticketer-Timestamp", timestamp)
	if w.Secret != "" {
		header.Set("X-Ticketer-Signature", sign(w.Secret, timestamp, d.Body))
	}

	res, err := s.client.Do(ctx, http.MethodPost, w.Url, header, []byte(d.Body))
	r := classify(res, err)
	r.problem = redact(r.problem, w.Secret, custom)
	r.body = excerpt(redact(r.body, w.Secret, custom))
	return r
}

// sign returns the value of X-Ticketer-Signature. The timestamp is signed too,
// so a receiver can refuse old requests that somebody repeats.
func sign(secret, timestamp, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "." + body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func classify(res *safehttp.Response, err error) result {
	if err != nil {
		// An address isn't refused by chance; anything else can be.
		_, blocked := errors.AsType[*safehttp.BlockedError](err)
		return result{problem: err.Error(), retry: !blocked}
	}
	r := result{status: res.Status, body: string(res.Body)}
	switch {
	case res.Status >= 200 && res.Status < 300:
		return r
	case res.Status >= 300 && res.Status < 400:
		r.problem = fmt.Sprintf("the receiver answered %d; redirects are not followed", res.Status)
		return r
	}
	r.problem = fmt.Sprintf("the receiver answered %d", res.Status)
	r.retry = res.Status == http.StatusRequestTimeout || res.Status == http.StatusTooManyRequests || res.Status >= 500
	r.retryAfter = retryAfter(res.Header.Get("Retry-After"))
	return r
}

// retryAfter reads a Retry-After header: seconds or a date. Anything else is 0.
func retryAfter(value string) time.Duration {
	if seconds, err := strconv.Atoi(value); err == nil {
		return time.Duration(min(max(seconds, 0), int(maxRetryAfter/time.Second))) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(time.Until(at), 0)
	}
	return 0
}

// redact takes the secret and header values out of what a receiver answered,
// in case it repeats what it got. That includes the parts of values such as
// "Bearer abc123" that are long enough to be a password.
func redact(s, secret string, headers map[string]string) string {
	private := []string{secret}
	for _, value := range headers {
		private = append(private, value)
		for _, part := range strings.Fields(value) {
			if len(part) >= 8 {
				private = append(private, part)
			}
		}
	}
	for _, p := range private {
		if quoted, err := json.Marshal(p); err == nil { // as an echo in JSON has it
			private = append(private, string(quoted[1:len(quoted)-1]))
		}
	}
	private = slices.DeleteFunc(private, func(p string) bool { return p == "" })
	// Longest first: a value can be part of another.
	slices.SortFunc(private, func(a, b string) int { return len(b) - len(a) })
	pairs := make([]string, 0, 2*len(private))
	for _, p := range private {
		pairs = append(pairs, p, "[redacted]")
	}
	return strings.NewReplacer(pairs...).Replace(s)
}

// excerpt is the start of s, as valid text.
func excerpt(s string) string {
	if len(s) > maxLoggedBody {
		end := maxLoggedBody
		for end > 0 && !utf8.RuneStart(s[end]) {
			end--
		}
		s = s[:end]
	}
	return strings.ToValidUTF8(s, "\uFFFD")
}
