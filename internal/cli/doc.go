package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-skills/internal/skills"
)

// kindArg parses a document kind argument.
func kindArg(s string) (skills.DocKind, error) {
	k := skills.DocKind(s)
	if err := skills.ValidDocKind(k); err != nil {
		return "", usagef("%v", err)
	}
	return k, nil
}

// readInput reads a file, or stdin for "-".
func readInput(cmd *cobra.Command, path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(cmd.InOrStdin())
	}
	return os.ReadFile(path)
}

func newDocCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "doc", Short: "Put, read and list the versioned documents of a spec"}
	put := &cobra.Command{
		Use:   "put <spec> <kind>",
		Short: "Store the next version of a document of any kind (plan, research, impl_plan, retro or a custom name); its headings rebuild the kind's card tree",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, err := kindArg(args[1])
			if err != nil {
				return err
			}
			file, _ := cmd.Flags().GetString("file")
			header, _ := cmd.Flags().GetString("header")
			in := skills.DocInput{Kind: kind}
			in.Note, _ = cmd.Flags().GetString("note")
			in.Topic, _ = cmd.Flags().GetString("topic")
			if file == "" {
				return usagef("--file is required (use - for stdin)")
			}
			if kind == skills.DocImplPlan {
				if header == "" {
					return usagef("an impl_plan needs --header FILE (JSON with goal, architecture, tech_stack, constraints, review_focus)")
				}
				raw, err := readInput(cmd, header)
				if err != nil {
					return err
				}
				in.ImplPlan = &skills.ImplPlan{}
				if err := json.Unmarshal(raw, in.ImplPlan); err != nil {
					return usagef("--header: %v", err)
				}
			}
			body, err := readInput(cmd, file)
			if err != nil {
				return err
			}
			in.Body = string(body)
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				d, err := svc.PutDoc(ctx, p, args[0], in)
				if err != nil {
					return result{}, err
				}
				return line(d, "stored %s v%d\n", d.Kind, d.Version)
			})
		},
	}
	put.Flags().String("file", "", "document body file, - for stdin (required)")
	put.Flags().String("header", "", "impl_plan header JSON file")
	put.Flags().String("note", "", "note describing the change")
	put.Flags().String("topic", "", "research topic")

	get := &cobra.Command{
		Use:   "get <spec> <kind>",
		Short: "Print a document body (the latest version unless --version is set)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, err := kindArg(args[1])
			if err != nil {
				return err
			}
			version, _ := cmd.Flags().GetInt("version")
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				d, err := svc.GetDoc(ctx, p, args[0], kind, version)
				if err != nil {
					return result{}, err
				}
				return result{d, func(w io.Writer) error { _, err := fmt.Fprint(w, d.Body); return err }}, nil
			})
		},
	}
	get.Flags().Int("version", 0, "version to print (default: latest)")

	versions := &cobra.Command{
		Use:   "versions <spec> <kind>",
		Short: "List the versions of a document, newest first",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, err := kindArg(args[1])
			if err != nil {
				return err
			}
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				ms, err := svc.ListDocs(ctx, p, args[0], kind)
				if err != nil {
					return result{}, err
				}
				return rows(ms, func(m skills.DocMeta) []any {
					return []any{fmt.Sprintf("v%d", m.Version), m.CreatedBy, m.CreatedAt.Format(time.RFC3339), m.Note}
				}), nil
			})
		},
	}
	cmd.AddCommand(put, get, versions)
	return cmd
}
