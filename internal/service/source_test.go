//go:build unit

package service_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MartinSimango/ticketer/internal/server/api"
	"github.com/MartinSimango/ticketer/internal/service"
	"github.com/MartinSimango/ticketer/internal/testsupport"
)

func withSources(t *testing.T) (fixture, *service.SourceService) {
	store := testsupport.NewStore(t)
	return fixtureOn(t, store), service.NewSourceService(store)
}

func folder(t *testing.T, name string) string {
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.Mkdir(path, 0o755))
	return path
}

func TestSourceService(t *testing.T) {
	f, sources := withSources(t)
	ctx := t.Context()
	got, err := sources.List(ctx, "web")
	require.NoError(t, err)
	assert.Equal(t, []api.Source{}, got)

	shop := folder(t, "My Shop")
	s, err := sources.Create(ctx, "web", api.SourceCreate{Path: " " + shop + "/./ "})
	require.NoError(t, err)
	assert.Equal(t, &api.Source{Slug: "my_shop", Name: "My Shop", Path: shop, Found: true}, s)
	api1, err := sources.Create(ctx, "WEB", api.SourceCreate{Path: folder(t, "x"), Name: p(" API "), GitUrl: p("git@github.com:ada/api.git")})
	require.NoError(t, err)
	assert.Equal(t, "api", api1.Slug)
	assert.Equal(t, "API", api1.Name)
	assert.Equal(t, "git@github.com:ada/api.git", api1.GitUrl)

	_, err = sources.Create(ctx, "WEB", api.SourceCreate{Path: shop})
	assertCode(t, err, service.CodeConflict)
	f.project("APP")
	_, err = sources.Create(ctx, "APP", api.SourceCreate{Path: shop})
	require.NoError(t, err, "projects can share a folder")

	s, err = sources.Update(ctx, "WEB", "my_shop", api.SourceUpdate{Name: p("Zebra"), GitUrl: p("https://github.com/ada/shop")})
	require.NoError(t, err)
	assert.Equal(t, &api.Source{Slug: "my_shop", Name: "Zebra", Path: shop, GitUrl: "https://github.com/ada/shop", Found: true}, s)
	require.NoError(t, os.Remove(shop))
	s.Found = false
	got, err = sources.List(ctx, "WEB")
	require.NoError(t, err)
	assert.Equal(t, []api.Source{*api1, *s}, got, "by name; a folder that is gone stays in the list")
	s, err = sources.Update(ctx, "WEB", "my_shop", api.SourceUpdate{GitUrl: p("")})
	require.NoError(t, err, "the rest can be changed while the folder is gone")
	assert.Empty(t, s.GitUrl)

	_, err = sources.Update(ctx, "WEB", "my_shop", api.SourceUpdate{Name: p(" ")})
	assertCode(t, err, service.CodeValidationFailed, "name")
	_, err = sources.Update(ctx, "WEB", "my_shop", api.SourceUpdate{Path: &shop})
	assertCode(t, err, service.CodeValidationFailed, "path")
	_, err = sources.Update(ctx, "WEB", "nope", api.SourceUpdate{})
	assertCode(t, err, service.CodeNotFound)
	_, err = sources.List(ctx, "NOPE")
	assertCode(t, err, service.CodeNotFound)
	_, err = sources.Create(ctx, "NOPE", api.SourceCreate{Path: t.TempDir()})
	assertCode(t, err, service.CodeNotFound)
	assertCode(t, sources.Delete(ctx, "WEB", "nope"), service.CodeNotFound)
	require.NoError(t, sources.Delete(ctx, "WEB", "api"))
	require.NoError(t, f.projects.Delete(ctx, "WEB"), "with its sources")
}

func TestSourceService_Path(t *testing.T) {
	_, sources := withSources(t)
	home := folder(t, "home")
	t.Setenv("HOME", home)
	require.NoError(t, os.Mkdir(filepath.Join(home, "code"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(home, "file"), nil, 0o600))

	s, err := sources.Create(t.Context(), "WEB", api.SourceCreate{Path: "~/code"})
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, "code"), s.Path)
	for path, want := range map[string]string{
		"": "required", " ": "required", "code": "full path", "./code": "full path", "~ada/code": "full path", "../x": "full path",
		"~/nope": "there is no folder " + filepath.Join(home, "nope"), filepath.Join(home, "file"): "there is no folder",
		home + "\n": "", home + "/a\nb": "control characters", home + "\x00": "control characters",
	} {
		_, err := sources.Create(t.Context(), "WEB", api.SourceCreate{Path: path, Name: p("n" + want)})
		if want == "" {
			require.NoError(t, err, "%q", path)
			continue
		}
		assertCode(t, err, service.CodeValidationFailed, "path")
		assert.ErrorContains(t, err, want, "%q", path)
	}
	_, err = sources.Create(t.Context(), "WEB", api.SourceCreate{Path: "/"})
	assertCode(t, err, service.CodeValidationFailed, "name")
}

func TestSourceService_GitAddress(t *testing.T) {
	_, sources := withSources(t)
	_, err := sources.Create(t.Context(), "WEB", api.SourceCreate{Path: t.TempDir(), Name: p("x")})
	require.NoError(t, err)
	set := func(address string) error {
		_, err := sources.Update(t.Context(), "WEB", "x", api.SourceUpdate{GitUrl: &address})
		return err
	}
	for _, ok := range []string{
		"", "https://github.com/ada/web.git", "http://git.local:3000/ada/web", "ssh://git@github.com:22/ada/web.git", "ssh://github.com/a/b",
		"git@github.com:ada/web.git", "github.com:ada/web.git", "git://example.com/web.git", "https://[::1]:3000/a", "git@gitlab.com:22ada/web",
	} {
		assert.NoError(t, set(ok), ok)
	}
	for _, bad := range []string{
		"web", "github.com/ada/web", "/Users/ada/web", "file:///etc", "ext::sh -c id", "ext::sh", "javascript://x/%0aalert(1)", "-oProxyCommand=x:y",
		"--upload-pack=x", "ssh://-oProxyCommand=x/y", "git@-o:x", "https://", "https:///x", "git@github.com:", "a b", "https://github.com/a\nb", "C:\\code",
		"git@github.com:-x",
	} {
		err := set(bad)
		if assert.Error(t, err, bad) {
			assertCode(t, err, service.CodeValidationFailed, "git_url")
			assert.ErrorContains(t, err, "must be an address", bad)
		}
	}
	for _, secret := range []string{
		"https://s3cret@github.com/ada/web.git", "https://ada:s3cret@github.com/ada/web", "http://:s3cret@x/y", "ssh://git:s3cret@github.com/a",
		"https://github.com/a?token=s3cret", "https://github.com/a#s3cret",
	} {
		err := set(secret)
		if assert.Error(t, err, secret) {
			assert.ErrorContains(t, err, "can't contain a user, password or token")
			assert.NotContains(t, err.Error(), "s3cret")
		}
	}
}

func TestTicketService_Source(t *testing.T) {
	f, sources := withSources(t)
	ctx := t.Context()
	_, err := f.tickets.Create(ctx, api.TicketCreate{Project: "WEB", Title: "x", Source: p("shop")})
	assertCode(t, err, service.CodeValidationFailed, "source")
	assert.ErrorContains(t, err, "the project has no sources")
	f.project("APP")
	path := t.TempDir()
	before := len(f.history(""))
	for _, in := range [][2]string{{"WEB", "Shop"}, {"WEB", "API"}, {"APP", "Mobile"}} {
		_, err := sources.Create(ctx, in[0], api.SourceCreate{Path: path, Name: &in[1]})
		require.NoError(t, err)
	}
	_, err = sources.Update(ctx, "WEB", "shop", api.SourceUpdate{Name: p("The Shop")})
	require.NoError(t, err)
	assert.Len(t, f.history(""), before, "sources make no events")

	a, err := f.tickets.Create(ctx, api.TicketCreate{Project: "WEB", Title: "a", Source: p("shop")})
	require.NoError(t, err)
	assert.Equal(t, "shop", a.Source)
	b := f.ticket("b", "todo")
	assert.Empty(t, b.Source)
	_, err = f.tickets.Update(ctx, b.Id, api.TicketUpdate{Source: p("mobile")})
	assertCode(t, err, service.CodeValidationFailed, "source")
	assert.ErrorContains(t, err, `Invalid source: "mobile" (use one of: api, shop)`, "not that of another project")
	b, err = f.tickets.Update(ctx, b.Id, api.TicketUpdate{Source: p("api")})
	require.NoError(t, err)
	assert.Equal(t, "api", b.Source)
	same, err := f.tickets.Update(ctx, b.Id, api.TicketUpdate{Source: p("api"), Title: p("b")})
	require.NoError(t, err)
	assert.Equal(t, b, same, "nothing changed")
	moved, err := f.tickets.Move(ctx, b.Id, api.TicketMove{Status: "done"})
	require.NoError(t, err)
	assert.Equal(t, "api", moved.Source)

	es := f.eventsOf(func() { require.NoError(t, sources.Delete(ctx, "WEB", "api")) })
	require.Len(t, es, 1)
	now, err := f.tickets.Get(ctx, b.Id)
	require.NoError(t, err)
	assert.Empty(t, now.Source)
	data(t, es[0], api.TicketUpdated, b.Id, map[string]any{"ticket": now, "previous": map[string]any{"source": "api"}})
	list, err := f.tickets.List(ctx, service.TicketFilter{Project: "WEB"})
	require.NoError(t, err)
	assert.Equal(t, []string{"shop", ""}, []string{list[0].Source, list[1].Source})
	a, err = f.tickets.Update(ctx, a.Id, api.TicketUpdate{Source: p("")})
	require.NoError(t, err)
	assert.Empty(t, a.Source)

	all, err := json.Marshal(f.history(""))
	require.NoError(t, err)
	assert.False(t, strings.Contains(string(all), path), "a folder never gets into an event")
}
