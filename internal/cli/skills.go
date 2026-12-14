package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-skills/internal/skills"
)

func newSkillsCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "skills", Short: "Show or install the any-skills agent skill"}
	cmd.AddCommand(&cobra.Command{
		Use:   "show",
		Short: "Print the skill text",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprint(cmd.OutOrStdout(), skills.Text())
			return err
		},
	})
	var dir string
	install := &cobra.Command{
		Use:   "install",
		Short: "Write the skill to <dir>/any-skills/SKILL.md",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := skills.Install(dir)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), path)
			return err
		},
	}
	install.Flags().StringVar(&dir, "dir", ".claude/skills", "skills directory")
	cmd.AddCommand(install)
	return cmd
}
