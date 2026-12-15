package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-skills/internal/skills"
)

func newCategoryCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "category", Short: "List, create, rename and delete categories"}
	cmd.AddCommand(newCategoryListCmd(), newCategoryCreateCmd(), newCategoryRenameCmd(), newCategoryDeleteCmd())
	return cmd
}

// categoryRev is the revision flag, else the current one of the named category.
func categoryRev(ctx context.Context, svc skills.Service, p skills.Principal, name string, rev int) (int, error) {
	if rev != 0 {
		return rev, nil
	}
	all, err := svc.Categories(ctx, p)
	if err != nil {
		return 0, err
	}
	for _, c := range all {
		if c.Name == name {
			return c.Rev, nil
		}
	}
	return 0, skills.NotFound("category %s", name)
}

func newCategoryListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the categories with the number of skills in each",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				all, err := svc.Categories(ctx, p)
				if err != nil {
					return err
				}
				if all == nil {
					all = []skills.Category{}
				}
				return printResult(cmd, all, func(w io.Writer) error {
					for _, c := range all {
						if _, err := fmt.Fprintf(w, "%s\t%d skills\trev %d\n", c.Name, c.Skills, c.Rev); err != nil {
							return err
						}
					}
					return nil
				})
			})
		},
	}
}

func newCategoryCreateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "create <name>",
		Short: "Create a category",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				c, err := svc.CreateCategory(ctx, p, args[0])
				if err != nil {
					return err
				}
				return printResult(cmd, c, func(w io.Writer) error {
					_, err := fmt.Fprintf(w, "created category %s\n", c.Name)
					return err
				})
			})
		},
	}
}

func newCategoryRenameCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rename <name> <new-name>",
		Short: "Rename a category; its skills follow at once",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			rev, _ := cmd.Flags().GetInt("rev")
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				rev, err := categoryRev(ctx, svc, p, args[0], rev)
				if err != nil {
					return err
				}
				c, err := svc.UpdateCategory(ctx, p, args[0], args[1], rev)
				if err != nil {
					return err
				}
				return printResult(cmd, c, func(w io.Writer) error {
					_, err := fmt.Fprintf(w, "renamed category %s to %s\n", args[0], c.Name)
					return err
				})
			})
		},
	}
	cmd.Flags().Int("rev", 0, "revision of the category (default: the current one)")
	return cmd
}

func newCategoryDeleteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete an empty category",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rev, _ := cmd.Flags().GetInt("rev")
			return run(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) error {
				rev, err := categoryRev(ctx, svc, p, args[0], rev)
				if err != nil {
					return err
				}
				if err := svc.DeleteCategory(ctx, p, args[0], rev); err != nil {
					return err
				}
				return printResult(cmd, map[string]string{"deleted": args[0]}, func(w io.Writer) error {
					_, err := fmt.Fprintf(w, "deleted category %s\n", args[0])
					return err
				})
			})
		},
	}
	cmd.Flags().Int("rev", 0, "revision of the category (default: the current one)")
	return cmd
}
