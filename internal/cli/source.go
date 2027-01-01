package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

func (a *app) sourceCommand() *cobra.Command {
	source := a.usesAPI(a.printsJSON(&cobra.Command{
		Use:   "source",
		Short: "List and change where a project's code is",
		Long: "List and change where a project's code is. A source is a folder, and optionally the\n" +
			"address of its Git repository. It is named by its slug, which never changes.",
	}))
	completeSlug := a.completeSource(projectArg)

	add := &cobra.Command{
		Use:   "add <project> <folder>",
		Short: "Add a folder with the project's code",
		Long: "Add a folder with the project's code. Ticketer only remembers where it is, and\n" +
			"changes nothing in it.",
		Example: `  ticketer source add WEB .
  ticketer source add WEB ~/code/shop --name Shop --git git@github.com:ada/shop.git`,
		Args:              arguments("project", "folder"),
		ValidArgsFunction: a.completeProjectThenFolder,
		RunE:              a.addSource,
	}
	add.Flags().String("name", "", "name (default: the folder's)")
	add.Flags().String("git", "", "`address` of its Git repository, without a password or token")

	update := &cobra.Command{
		Use:               "update <project> <source>",
		Short:             "Change the given fields of a source. The slug stays",
		Example:           `  ticketer source update WEB shop --path ~/work/shop --git ""`,
		Args:              arguments("project", "source"),
		ValidArgsFunction: completeArgs(a.completeProject, completeSlug),
		RunE:              a.updateSource,
	}
	update.Flags().String("name", "", "name")
	update.Flags().String("path", "", "the `folder`")
	update.Flags().String("git", "", "`address` of its Git repository; empty for none")
	_ = update.MarkFlagDirname("path")
	for _, cmd := range []*cobra.Command{add, update} {
		completeFlag(cmd, "name", nil)
		completeFlag(cmd, "git", nil)
	}

	remove := &cobra.Command{
		Use:   "delete <project> <source>",
		Short: "Forget a source. The folder stays as it is",
		Long: "Forget a source. The folder stays as it is, and so do the tickets, which then\n" +
			"don't name a source any more.",
		Args:              arguments("project", "source"),
		ValidArgsFunction: completeArgs(a.completeProject, completeSlug),
		RunE:              a.deleteSource,
	}
	addYes(remove)

	source.AddCommand(
		&cobra.Command{
			Use:               "list <project>",
			Short:             "List where a project's code is",
			Args:              arguments("project"),
			ValidArgsFunction: completeArgs(a.completeProject),
			RunE:              a.listSources,
		},
		add, update, remove,
	)
	return source
}

func (a *app) completeProjectThenFolder(cmd *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 1 {
		return nil, cobra.ShellCompDirectiveFilterDirs
	}
	return completeArgs(a.completeProject)(cmd, args, typed)
}

func (a *app) listSources(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	sources, err := c.ListSources(cmd.Context(), args[0])
	if err != nil {
		return err
	}
	rows := make([][]string, len(sources))
	for i, s := range sources {
		path := s.Path
		if !s.Found {
			path += " (not found)"
		}
		rows[i] = []string{s.Slug, s.Name, path, s.GitUrl}
	}
	return a.table("sources", []string{"SOURCE", "NAME", "FOLDER", "GIT"}, rows)
}

func (a *app) addSource(cmd *cobra.Command, args []string) error {
	path, err := fullPath(args[1])
	if err != nil {
		return err
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	s, err := c.CreateSource(cmd.Context(), args[0], api.SourceCreate{Path: path, Name: given(cmd, "name"), GitUrl: given(cmd, "git")})
	if err != nil {
		return err
	}
	return a.say("Added source %s: %s", s.Slug, s.Path)
}

func (a *app) updateSource(cmd *cobra.Command, args []string) error {
	in := api.SourceUpdate{Name: given(cmd, "name"), Path: given(cmd, "path"), GitUrl: given(cmd, "git")}
	if in == (api.SourceUpdate{}) {
		return &usageError{"say what to change with --name, --path or --git"}
	}
	if in.Path != nil {
		path, err := fullPath(*in.Path)
		if err != nil {
			return err
		}
		in.Path = &path
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	s, err := c.UpdateSource(cmd.Context(), args[0], args[1], in)
	if err != nil {
		return err
	}
	return a.say("Updated source %s: %s", s.Slug, s.Path)
}

// fullPath makes a folder one that the daemon understands too, which runs in
// another folder. It knows what ~ is, for when the shell left that.
func fullPath(path string) (string, error) {
	if path == "" || strings.HasPrefix(path, "~") {
		return path, nil
	}
	return filepath.Abs(path)
}

func (a *app) deleteSource(cmd *cobra.Command, args []string) error {
	project, slug := args[0], args[1]
	yes, err := a.confirmed(cmd)
	if err != nil {
		return err
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	sources, err := c.ListSources(cmd.Context(), project)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(sources, func(s api.Source) bool { return s.Slug == slug })
	if i < 0 { // as the API would say
		return &client.Error{Status: http.StatusNotFound, Code: "not_found", Message: fmt.Sprintf("Source not found in %s: %s", project, slug)}
	}
	var answers []json.RawMessage
	if err := json.Unmarshal(a.answer, &answers); err != nil {
		return err
	}
	a.answer = append(answers[i], '\n')
	if !yes {
		if err := a.confirm(fmt.Sprintf("Forget source %s: %s?", slug, sources[i].Path)); err != nil {
			return err
		}
	}
	if err := c.DeleteSource(cmd.Context(), project, slug); err != nil {
		return err
	}
	return a.say("Forgot source %s: %s", slug, sources[i].Path)
}
