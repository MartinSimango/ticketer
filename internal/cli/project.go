package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/MartinSimango/ticketer/internal/server/api"
)

func (a *app) projectCommand() *cobra.Command {
	project := a.usesAPI(a.printsJSON(&cobra.Command{
		Use:   "project",
		Short: "List and change projects",
	}))
	remove := &cobra.Command{
		Use:               "delete <project>",
		Short:             "Delete a project with its columns and tickets",
		Args:              arguments("project"),
		ValidArgsFunction: completeArgs(a.completeProject),
		RunE:              a.deleteProject,
	}
	addYes(remove)
	project.AddCommand(
		&cobra.Command{
			Use:               "list",
			Short:             "List the projects",
			Args:              arguments(),
			ValidArgsFunction: completeArgs(),
			RunE:              a.listProjects,
		},
		&cobra.Command{
			Use:               "create <key> <name>",
			Short:             "Create a project. Its ticket ids start with the key",
			Example:           `  ticketer project create WEB "Web App"`,
			Args:              arguments("key", "name"),
			ValidArgsFunction: completeArgs(),
			RunE:              a.createProject,
		},
		&cobra.Command{
			Use:               "show <project>",
			Short:             "Show a project",
			Args:              arguments("project"),
			ValidArgsFunction: completeArgs(a.completeProject),
			RunE:              a.showProject,
		},
		&cobra.Command{
			Use:               "rename <project> <name>",
			Short:             "Change a project's name. The key stays",
			Args:              arguments("project", "name"),
			ValidArgsFunction: completeArgs(a.completeProject),
			RunE:              a.renameProject,
		},
		remove,
	)
	return project
}

func (a *app) listProjects(cmd *cobra.Command, _ []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	projects, err := c.ListProjects(cmd.Context())
	if err != nil {
		return err
	}
	rows := make([][]string, len(projects))
	for i, p := range projects {
		rows[i] = []string{p.Key, p.Name}
	}
	return a.table("projects", []string{"KEY", "NAME"}, rows)
}

func (a *app) createProject(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	p, err := c.CreateProject(cmd.Context(), api.ProjectCreate{Key: args[0], Name: args[1]})
	if err != nil {
		return err
	}
	return a.say("Created project %s: %s", p.Key, p.Name)
}

func (a *app) showProject(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	p, err := c.GetProject(cmd.Context(), args[0])
	if err != nil {
		return err
	}
	return a.details("", [2]string{"Key", p.Key}, [2]string{"Name", p.Name}, [2]string{"ID", p.Id},
		[2]string{"Created", localTime(p.CreatedAt)})
}

func (a *app) renameProject(cmd *cobra.Command, args []string) error {
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	p, err := c.UpdateProject(cmd.Context(), args[0], api.ProjectUpdate{Name: args[1]})
	if err != nil {
		return err
	}
	return a.say("Renamed project %s: %s", p.Key, p.Name)
}

func (a *app) deleteProject(cmd *cobra.Command, args []string) error {
	yes, err := a.confirmed(cmd)
	if err != nil {
		return err
	}
	c, err := a.client(cmd)
	if err != nil {
		return err
	}
	p, err := c.GetProject(cmd.Context(), args[0])
	if err != nil {
		return err
	}
	deleted := a.answer
	if !yes {
		tickets, err := c.ListTickets(cmd.Context(), api.ListTicketsParams{Project: &p.Id})
		if err != nil {
			return err
		}
		if err := a.confirm(fmt.Sprintf("Delete project %s: %s, and its %d ticket(s)?", p.Key, p.Name, len(tickets))); err != nil {
			return err
		}
	}
	if err := c.DeleteProject(cmd.Context(), p.Id); err != nil {
		return err
	}
	a.answer = deleted
	return a.say("Deleted project %s: %s", p.Key, p.Name)
}
