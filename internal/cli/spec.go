package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-skills/internal/skills"
)

func newSpecCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "spec", Short: "Create, list, show and update specs"}
	create := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a spec in draft",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			title, _ := cmd.Flags().GetString("title")
			labels, _ := cmd.Flags().GetStringArray("label")
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				s, err := svc.CreateSpec(ctx, p, skills.SpecInput{Name: args[0], Title: title, Labels: labels})
				if err != nil {
					return result{}, err
				}
				return line(s, "created %s %s\n", s.Ref(), s.Name)
			})
		},
	}
	create.Flags().String("title", "", "spec title (required)")
	create.Flags().StringArray("label", nil, "label; repeat for several")
	_ = create.MarkFlagRequired("title")

	list := &cobra.Command{
		Use:   "list",
		Short: "List specs",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			status, _ := cmd.Flags().GetString("status")
			label, _ := cmd.Flags().GetString("label")
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				ss, err := svc.ListSpecs(ctx, p, skills.SpecFilter{Status: skills.SpecStatus(status), Label: label})
				if err != nil {
					return result{}, err
				}
				return rows(ss, func(s skills.Spec) []any { return []any{s.Ref(), s.Name, s.Status, s.Title} }), nil
			})
		},
	}
	list.Flags().String("status", "", "only specs in this status")
	list.Flags().String("label", "", "only specs with this label")

	get := &cobra.Command{
		Use:   "get <spec>",
		Short: "Show a spec: status, labels, documents, progress, blockers and last approval",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				v, err := svc.GetSpec(ctx, p, args[0])
				if err != nil {
					return result{}, err
				}
				return result{v, func(w io.Writer) error { return writeSpecView(w, v) }}, nil
			})
		},
	}

	update := &cobra.Command{
		Use:   "update <spec>",
		Short: "Change a spec's title, labels or status",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var patch skills.SpecPatch
			if cmd.Flags().Changed("title") {
				t, _ := cmd.Flags().GetString("title")
				patch.Title = &t
			}
			if cmd.Flags().Changed("label") {
				l, _ := cmd.Flags().GetStringArray("label")
				patch.Labels = &l
			}
			if cmd.Flags().Changed("status") {
				s, _ := cmd.Flags().GetString("status")
				st := skills.SpecStatus(s)
				patch.Status = &st
			}
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				s, err := svc.UpdateSpec(ctx, p, args[0], patch)
				if err != nil {
					return result{}, err
				}
				return line(s, "updated %s %s [%s]\n", s.Ref(), s.Name, s.Status)
			})
		},
	}
	update.Flags().String("title", "", "new title")
	update.Flags().StringArray("label", nil, "replace the labels; repeat for several")
	update.Flags().String("status", "", "move the spec to this status")

	cmd.AddCommand(create, list, get, update)
	return cmd
}

func writeSpecView(w io.Writer, v skills.SpecView) error {
	s := v.Spec
	var docs []string
	for _, d := range v.Docs {
		docs = append(docs, fmt.Sprintf("%s v%d", d.Kind, d.Version))
	}
	var blocked []string
	for _, r := range v.BlockedBy {
		blocked = append(blocked, r.String())
	}
	approval := "none"
	if a := v.Approval; a != nil {
		approval = fmt.Sprintf("%s by %s", a.Verdict, a.By)
	}
	_, err := fmt.Fprintf(w, "%s %s [%s] %s\nlabels: %s\ndocs: %s\nprogress: %d/%d (%d%%)\nblocked by: %s\napproval: %s\n",
		s.Ref(), s.Name, s.Status, s.Title, strings.Join(s.Labels, ","), strings.Join(docs, ", "),
		v.Progress.Done, v.Progress.Total, v.Progress.Percent, strings.Join(blocked, ","), approval)
	return err
}
