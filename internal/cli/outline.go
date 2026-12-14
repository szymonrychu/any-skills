package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// writeOutline prints one line per card, indented by depth: id and title.
func writeOutline(w io.Writer, nodes []skills.OutlineNode, depth int) error {
	for _, n := range nodes {
		if _, err := fmt.Fprintf(w, "%s%d %s\n", strings.Repeat("  ", depth), n.ID, n.Title); err != nil {
			return err
		}
		if err := writeOutline(w, n.Children, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func newOutlineCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "outline", Short: "Read and publish a document's card tree"}

	get := &cobra.Command{
		Use:   "get <spec> <kind>",
		Short: "Print the card tree: indented ids and titles",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			key, err := cardKey(cmd, args[1])
			if err != nil {
				return err
			}
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				nodes, err := svc.Outline(ctx, p, args[0], key)
				if err != nil {
					return result{}, err
				}
				return result{nodes, func(w io.Writer) error { return writeOutline(w, nodes, 0) }}, nil
			})
		},
	}
	get.Flags().String("topic", "", "research topic")

	publish := &cobra.Command{
		Use:   "publish <spec> <kind>",
		Short: "Compile the card tree into the next version of the document",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			key, err := cardKey(cmd, args[1])
			if err != nil {
				return err
			}
			note, _ := cmd.Flags().GetString("note")
			var header *skills.ImplPlan
			if f, _ := cmd.Flags().GetString("impl-plan-file"); f != "" {
				raw, err := readInput(cmd, f)
				if err != nil {
					return err
				}
				header = &skills.ImplPlan{}
				if err := json.Unmarshal(raw, header); err != nil {
					return usagef("--impl-plan-file: %v", err)
				}
			}
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				d, err := svc.PublishOutline(ctx, p, args[0], key, header, note)
				if err != nil {
					return result{}, err
				}
				return line(d, "published %s v%d\n", d.Kind, d.Version)
			})
		},
	}
	publish.Flags().String("topic", "", "research topic")
	publish.Flags().String("note", "", "note describing the change")
	publish.Flags().String("impl-plan-file", "", "impl_plan header JSON file (default: the latest version's header)")

	imp := &cobra.Command{
		Use:   "import <spec> <kind>",
		Short: "Build the card tree from markdown headings (--file, - for stdin) or from the latest document (--from-document)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			key, err := cardKey(cmd, args[1])
			if err != nil {
				return err
			}
			in := skills.OutlineImport{CardKey: key}
			in.Title, _ = cmd.Flags().GetString("title")
			in.SplitLevel, _ = cmd.Flags().GetInt("split-level")
			in.Replace, _ = cmd.Flags().GetBool("replace")
			in.FromDocument, _ = cmd.Flags().GetBool("from-document")
			if f, _ := cmd.Flags().GetString("file"); f != "" {
				raw, err := readInput(cmd, f)
				if err != nil {
					return err
				}
				in.Markdown = string(raw)
			}
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				cards, err := svc.ImportOutline(ctx, p, args[0], in)
				if err != nil {
					return result{}, err
				}
				return line(cards, "imported %d cards\n", len(cards))
			})
		},
	}
	imp.Flags().String("topic", "", "research topic")
	imp.Flags().String("file", "", "markdown file, - for stdin")
	imp.Flags().Bool("from-document", false, "import the latest published version of this kind")
	imp.Flags().String("title", "", "root card title when the markdown has no single top heading")
	imp.Flags().Int("split-level", 0, "deepest heading level that becomes a card (1 to 6, default 6)")
	imp.Flags().Bool("replace", false, "replace a tree that already has cards")

	cmd.AddCommand(get, publish, imp)
	return cmd
}
