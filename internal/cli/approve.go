package cli

import (
	"context"
	"time"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-skills/internal/skills"
)

func newApproveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "approve <spec>",
		Short: "Approve or reject a spec in review",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			verdict, _ := cmd.Flags().GetString("verdict")
			note, _ := cmd.Flags().GetString("note")
			if verdict != string(skills.VerdictApprove) && verdict != string(skills.VerdictReject) {
				return usagef("--verdict: want approve or reject, got %q", verdict)
			}
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				a, err := svc.Approve(ctx, p, args[0], skills.ApprovalInput{Verdict: skills.Verdict(verdict), Note: note})
				if err != nil {
					return result{}, err
				}
				return line(a, "%s %s\n", a.Verdict, a.Spec)
			})
		},
	}
	cmd.Flags().String("verdict", "", "approve or reject (required)")
	cmd.Flags().String("note", "", "note recorded with the verdict")
	return cmd
}

func newApprovalsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "approvals <spec>",
		Short: "List the approvals of a spec, newest first",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return serve(cmd, func(ctx context.Context, svc skills.Service, p skills.Principal) (result, error) {
				as, err := svc.ListApprovals(ctx, p, args[0])
				if err != nil {
					return result{}, err
				}
				return rows(as, func(a skills.Approval) []any {
					return []any{a.Verdict, a.By, a.At.Format(time.RFC3339), a.Note}
				}), nil
			})
		},
	}
}
