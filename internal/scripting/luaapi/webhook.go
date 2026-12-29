package luaapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/MartinSimango/ticketer/internal/safehttp"
)

// post sends a table as JSON. safehttp doesn't follow redirects, so checking
// the host once is enough.
func (a *pluginAPI) post(ctx context.Context, in arguments) (any, error) {
	url, err := in.text(1, "a URL")
	if err != nil {
		return nil, err
	}
	host, port, err := safehttp.HostPort(url)
	if err != nil {
		return nil, err
	}
	if err := a.plugin.RequireNetwork(host, port); err != nil {
		return nil, err
	}
	payload := in.get(2)
	switch payload.(type) {
	case map[string]any, []any:
	default:
		return nil, in.wrong(2, "must be a table, which is sent as JSON")
	}
	body, err := in.json(2, payload)
	if err != nil {
		return nil, err
	}
	res, err := a.svc.send(ctx, url, body)
	if err != nil {
		return nil, err
	}
	return map[string]any{"status": res.Status, "body": string(res.Body)}, nil
}

// send posts JSON. An answer that isn't a success is an error, and then there is
// a response too.
func (svc Services) send(ctx context.Context, url string, body []byte) (*safehttp.Response, error) {
	header := http.Header{"Content-Type": {"application/json"}, "User-Agent": {svc.UserAgent}}
	res, err := svc.HTTP.Do(ctx, http.MethodPost, url, header, body)
	switch {
	case err != nil:
		return nil, err
	case res.Status >= 300 && res.Status < 400:
		return res, fmt.Errorf("the receiver answered %d; redirects are not followed", res.Status)
	case res.Status < 200 || res.Status > 299:
		return res, fmt.Errorf("the receiver answered %d", res.Status)
	}
	return res, nil
}
