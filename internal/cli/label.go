package cli

import (
	"strconv"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

func (a *app) labelCommand() *cobra.Command {
	label := a.usesAPI(a.printsJSON(&cobra.Command{
		Use:   "label",
		Short: "List labels",
	}))
	list := &cobra.Command{
		Use:               "list",
		Short:             "List the labels in use with their ticket counts",
		Args:              arguments(),
		ValidArgsFunction: completeArgs(),
		RunE:              a.listLabels,
	}
	list.Flags().String("project", "", "only this `project`")
	completeFlag(list, "project", a.completeProject)
	label.AddCommand(list)
	return label
}

func (a *app) listLabels(cmd *cobra.Command, _ []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	labels, err := c.ListLabels(cmd.Context(), api.ListLabelsParams{Project: given(cmd, "project")})
	if err != nil {
		return err
	}
	rows := make([][]string, len(labels))
	for i, l := range labels {
		rows[i] = []string{strconv.Itoa(l.Count), l.Label}
	}
	return a.table("labels", []string{"TICKETS", "LABEL"}, rows)
}
