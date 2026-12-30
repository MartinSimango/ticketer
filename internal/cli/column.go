package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/client"
	"github.com/MartinSimango/ticketer/internal/server/api"
)

func (a *app) columnCommand() *cobra.Command {
	column := a.usesAPI(a.printsJSON(&cobra.Command{
		Use:   "column",
		Short: "List and change a project's columns",
		Long: "List and change a project's columns. A column is named by its slug, such as\n" +
			"in_progress, which is the status of its tickets and never changes.",
	}))
	completeSlug := a.completeColumn(projectArg)

	create := &cobra.Command{
		Use:               "create <project> <name>",
		Short:             "Add a column at the end",
		Example:           `  ticketer column create WEB "In Review"`,
		Args:              arguments("project", "name"),
		ValidArgsFunction: completeArgs(a.completeProject),
		RunE:              a.createColumn,
	}
	create.Flags().Bool("off-board", false, "keep it off the board, like the backlog")

	remove := &cobra.Command{
		Use:               "delete <project> <column>",
		Example:           "  ticketer column delete WEB in_review --move-to done",
		Short:             "Delete a column",
		Args:              arguments("project", "column"),
		ValidArgsFunction: completeArgs(a.completeProject, completeSlug),
		RunE:              a.deleteColumn,
	}
	addYes(remove)
	remove.Flags().String("move-to", "", "`column` that takes its tickets; needed if it has any")
	completeFlag(remove, "move-to", completeSlug)

	column.AddCommand(
		&cobra.Command{
			Use:               "list <project>",
			Short:             "List a project's columns in order",
			Args:              arguments("project"),
			ValidArgsFunction: completeArgs(a.completeProject),
			RunE:              a.listColumns,
		},
		create,
		&cobra.Command{
			Use:               "rename <project> <column> <name>",
			Short:             "Change a column's name. The slug stays",
			Example:           `  ticketer column rename WEB in_review "Code Review"`,
			Args:              arguments("project", "column", "name"),
			ValidArgsFunction: completeArgs(a.completeProject, completeSlug),
			RunE:              a.renameColumn,
		},
		&cobra.Command{
			Use:               "show <project> <column>",
			Short:             "Show a column on the board",
			Args:              arguments("project", "column"),
			ValidArgsFunction: completeArgs(a.completeProject, completeSlug),
			RunE:              func(cmd *cobra.Command, args []string) error { return a.setOnBoard(cmd, args, true) },
		},
		&cobra.Command{
			Use:               "hide <project> <column>",
			Short:             "Keep a column off the board, like the backlog",
			Args:              arguments("project", "column"),
			ValidArgsFunction: completeArgs(a.completeProject, completeSlug),
			RunE:              func(cmd *cobra.Command, args []string) error { return a.setOnBoard(cmd, args, false) },
		},
		&cobra.Command{
			Use:               "move <project> <column> <position>",
			Short:             "Move a column to a place, counted from 0",
			Example:           "  ticketer column move WEB in_review 2",
			Args:              arguments("project", "column", "position"),
			ValidArgsFunction: completeArgs(a.completeProject, completeSlug),
			RunE:              a.moveColumn,
		},
		remove,
	)
	return column
}

func (a *app) listColumns(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	columns, err := c.ListColumns(cmd.Context(), args[0])
	if err != nil {
		return err
	}
	return a.printColumns(columns)
}

func (a *app) printColumns(columns []api.Column) error {
	rows := make([][]string, len(columns))
	for i, c := range columns {
		rows[i] = []string{c.Slug, yesNo(c.OnBoard), c.Name}
	}
	return a.table("columns", []string{"COLUMN", "ON BOARD", "NAME"}, rows)
}

func (a *app) createColumn(cmd *cobra.Command, args []string) error {
	in := api.ColumnCreate{Name: args[1]}
	if off, _ := cmd.Flags().GetBool("off-board"); off {
		in.OnBoard = new(bool)
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	col, err := c.CreateColumn(cmd.Context(), args[0], in)
	if err != nil {
		return err
	}
	return a.say("Created column %s: %s", col.Slug, col.Name)
}

func (a *app) renameColumn(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	col, err := c.UpdateColumn(cmd.Context(), args[0], args[1], api.ColumnUpdate{Name: &args[2]})
	if err != nil {
		return err
	}
	return a.say("Renamed column %s: %s", col.Slug, col.Name)
}

func (a *app) setOnBoard(cmd *cobra.Command, args []string, onBoard bool) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	col, err := c.UpdateColumn(cmd.Context(), args[0], args[1], api.ColumnUpdate{OnBoard: &onBoard})
	if err != nil {
		return err
	}
	if col.OnBoard {
		return a.say("Column %s is on the board", col.Slug)
	}
	return a.say("Column %s is off the board", col.Slug)
}

func (a *app) moveColumn(cmd *cobra.Command, args []string) error {
	project, slug := args[0], args[1]
	position, err := strconv.Atoi(args[2])
	if err != nil || position < 0 {
		return &usageError{fmt.Sprintf("the position must be a number from 0, got %q", args[2])}
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	columns, err := c.ListColumns(cmd.Context(), project)
	if err != nil {
		return err
	}
	if _, err := findColumn(columns, project, slug); err != nil {
		return err
	}
	var slugs []string
	for _, col := range columns {
		if col.Slug != slug {
			slugs = append(slugs, col.Slug)
		}
	}
	slugs = slices.Insert(slugs, min(position, len(slugs)), slug)
	if columns, err = c.ReorderColumns(cmd.Context(), project, slugs); err != nil {
		return err
	}
	return a.printColumns(columns)
}

func (a *app) deleteColumn(cmd *cobra.Command, args []string) error {
	project, slug := args[0], args[1]
	yes, err := a.confirmed(cmd)
	if err != nil {
		return err
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	columns, err := c.ListColumns(cmd.Context(), project)
	if err != nil {
		return err
	}
	i, err := findColumn(columns, project, slug)
	if err != nil {
		return err
	}
	var answers []json.RawMessage
	if err := json.Unmarshal(a.answer, &answers); err != nil {
		return err
	}
	a.answer = append(answers[i], '\n')

	params := api.DeleteColumnParams{MoveTo: given(cmd, "move-to")}
	if !yes {
		question := fmt.Sprintf("Delete column %s: %s?", slug, columns[i].Name)
		if params.MoveTo != nil {
			question = fmt.Sprintf("Delete column %s: %s, and move its tickets to %s?", slug, columns[i].Name, *params.MoveTo)
		}
		if err := a.confirm(question); err != nil {
			return err
		}
	}
	if err := c.DeleteColumn(cmd.Context(), project, slug, params); err != nil {
		return err
	}
	return a.say("Deleted column %s: %s", slug, columns[i].Name)
}

// findColumn returns the column's index, or the error the API would give.
func findColumn(columns []api.Column, project, slug string) (int, error) {
	i := slices.IndexFunc(columns, func(c api.Column) bool { return c.Slug == slug })
	if i < 0 {
		return 0, &client.Error{Status: http.StatusNotFound, Code: "not_found",
			Message: fmt.Sprintf("Column not found in %s: %s", project, slug)}
	}
	return i, nil
}
