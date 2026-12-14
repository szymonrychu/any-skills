package cli

import (
	"context"
	"encoding/json"
	"math"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// atoi parses a card id argument.
func atoi(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, usagef("%q: want a number", s)
	}
	return n, nil
}

// positionFlag reads --position; unset means append (past the end).
func positionFlag(cmd *cobra.Command) int {
	if !cmd.Flags().Changed("position") {
		return math.MaxInt32
	}
	n, _ := cmd.Flags().GetInt("position")
	return n
}

// bodyFlags reads --body, or --file (- for stdin) when it is set.
func bodyFlags(cmd *cobra.Command) (string, error) {
	if cmd.Flags().Changed("body") && cmd.Flags().Changed("file") {
		return "", usagef("--body and --file are mutually exclusive")
	}
	file, _ := cmd.Flags().GetString("file")
	if file == "" {
		return cmd.Flags().GetString("body")
	}
	raw, err := readInput(cmd, file)
	return string(raw), err
}

func addBodyFlags(cmd *cobra.Command) {
	cmd.Flags().String("body", "", "card body (markdown)")
	cmd.Flags().String("file", "", "read the body from FILE, - for stdin")
}

func addPlaceFlags(cmd *cobra.Command, parentHelp string) {
	cmd.Flags().Int("parent", 0, parentHelp)
	cmd.Flags().Int("position", 0, "0-based position among siblings (default: last)")
}

// cardKey builds the CardKey from a kind argument and --topic.
func cardKey(cmd *cobra.Command, kindName string) (skills.CardKey, error) {
	kind, err := kindArg(kindName)
	if err != nil {
		return skills.CardKey{}, err
	}
	key := skills.CardKey{Kind: kind}
	key.Topic, _ = cmd.Flags().GetString("topic")
	return key, nil
}

func cardLine(c skills.Card, verb string) (result, error) {
	return line(c, "%s card %d %q\n", verb, c.ID, c.Title)
}

func newCardCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "card", Short: "Edit the cards of a document tree"}

	add := &cobra.Command{
		Use:   "add <spec> <kind>",
		Short: "Add a card (the first card without --parent is the root)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, err := kindArg(args[1])
			if err != nil {
				return err
			}
			body, err := bodyFlags(cmd)
			if err != nil {
				return err
			}
			in := skills.CardInput{Kind: kind, Position: positionFlag(cmd), Body: body}
			in.Topic, _ = cmd.Flags().GetString("topic")
			in.Parent, _ = cmd.Flags().GetInt("parent")
			in.Title, _ = cmd.Flags().GetString("title")
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				c, err := svc.AddCard(ctx, p, args[0], in)
				if err != nil {
					return result{}, err
				}
				return cardLine(c, "added")
			})
		},
	}
	add.Flags().String("topic", "", "research topic")
	add.Flags().String("title", "", "card title (required)")
	_ = add.MarkFlagRequired("title")
	addPlaceFlags(add, "parent card id (0 adds the root)")
	addBodyFlags(add)

	update := &cobra.Command{
		Use:   "update <spec> <id>",
		Short: "Change the title or body of a card",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := atoi(args[1])
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("title") && !cmd.Flags().Changed("body") && !cmd.Flags().Changed("file") {
				return usagef("give at least one of --title, --body, --file")
			}
			var patch skills.CardPatch
			if cmd.Flags().Changed("title") {
				t, _ := cmd.Flags().GetString("title")
				patch.Title = &t
			}
			if cmd.Flags().Changed("body") || cmd.Flags().Changed("file") {
				b, err := bodyFlags(cmd)
				if err != nil {
					return err
				}
				patch.Body = &b
			}
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				c, err := svc.UpdateCard(ctx, p, args[0], id, patch)
				if err != nil {
					return result{}, err
				}
				return cardLine(c, "updated")
			})
		},
	}
	update.Flags().String("title", "", "new title")
	addBodyFlags(update)

	move := &cobra.Command{
		Use:   "move <spec> <id>",
		Short: "Move a card with its branch under another parent",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := atoi(args[1])
			if err != nil {
				return err
			}
			parent, _ := cmd.Flags().GetInt("parent")
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				c, err := svc.MoveCard(ctx, p, args[0], id, parent, positionFlag(cmd))
				if err != nil {
					return result{}, err
				}
				return line(c, "moved card %d under %d at %d\n", c.ID, c.Parent, c.Position)
			})
		},
	}
	addPlaceFlags(move, "new parent card id")
	_ = move.MarkFlagRequired("parent")

	del := &cobra.Command{
		Use:   "delete <spec> <id>",
		Short: "Delete a card and its branch",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := atoi(args[1])
			if err != nil {
				return err
			}
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				if err := svc.DeleteCard(ctx, p, args[0], id); err != nil {
					return result{}, err
				}
				return line(map[string]int{"deleted": id}, "deleted card %d\n", id)
			})
		},
	}

	split := &cobra.Command{
		Use:   "split <spec> <id>",
		Short: "Cut a card body at a rune (character) offset; the tail becomes the next sibling",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := atoi(args[1])
			if err != nil {
				return err
			}
			at, _ := cmd.Flags().GetInt("at")
			title, _ := cmd.Flags().GetString("title")
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				c, err := svc.SplitCard(ctx, p, args[0], id, at, title)
				if err != nil {
					return result{}, err
				}
				return cardLine(c, "split into")
			})
		},
	}
	split.Flags().Int("at", 0, "rune (character) offset in the body to cut at")
	split.Flags().String("title", "", "title of the new card (required)")
	_ = split.MarkFlagRequired("title")

	join := &cobra.Command{
		Use:   "join <spec> <id>",
		Short: "Merge a card into its previous sibling",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := atoi(args[1])
			if err != nil {
				return err
			}
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				c, err := svc.JoinCard(ctx, p, args[0], id)
				if err != nil {
					return result{}, err
				}
				return cardLine(c, "joined into")
			})
		},
	}

	tree := &cobra.Command{
		Use:   "tree <spec> <kind>",
		Short: "Add a nested subtree from a JSON file of {title, body, children} nodes",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			key, err := cardKey(cmd, args[1])
			if err != nil {
				return err
			}
			file, _ := cmd.Flags().GetString("file")
			if file == "" {
				return usagef("--file is required (use - for stdin)")
			}
			raw, err := readInput(cmd, file)
			if err != nil {
				return err
			}
			var nodes []skills.CardNode
			if err := json.Unmarshal(raw, &nodes); err != nil {
				return usagef("--file: %v", err)
			}
			parent, _ := cmd.Flags().GetInt("parent")
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				cs, err := svc.AddCardTree(ctx, p, args[0], key, parent, positionFlag(cmd), nodes)
				if err != nil {
					return result{}, err
				}
				return rows(cs, func(c skills.Card) []any { return []any{c.ID, c.Parent, c.Title} }), nil
			})
		},
	}
	tree.Flags().String("topic", "", "research topic")
	tree.Flags().String("file", "", "JSON array of nodes, - for stdin (required)")
	addPlaceFlags(tree, "parent card id (0 adds the root)")

	cmd.AddCommand(add, update, move, del, split, join, tree)
	return cmd
}
