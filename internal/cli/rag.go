package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/szymonrychu/any-skills/internal/engine"
	"github.com/szymonrychu/any-skills/internal/ragpush"
)

func newRagCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "rag", Short: "Push specs and tasks to any-rag"}
	cmd.AddCommand(&cobra.Command{
		Use:   "push",
		Short: "Push the specs changed since the last push to any-rag (once, for the local tenant)",
		Long: "Render every spec touched since the stored cursor and upload it to rag.url (collection rag.collection, token rag.token). " +
			"The cursor lives in the local database, so the command is refused when remote.url is set.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) (err error) {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			if cfg.Remote.URL != "" {
				return &ConfigError{Err: errors.New("rag push: the cursor is local, unset remote.url")}
			}
			if cfg.RAG.URL == "" {
				return &ConfigError{Err: errors.New("rag.url: required by rag push")}
			}
			tenant, err := localTenant(cmd)
			if err != nil {
				return err
			}
			e, err := engine.New(cmd.Context(), cfg, tenant)
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, e.Close()) }()
			p := &ragpush.Pusher{Svc: e, Src: e, HTTP: ragpush.HTTPClient(cmd.Context(), cfg.RAG),
				URL: cfg.RAG.URL, Token: cfg.RAG.Token, Collection: cfg.RAG.Collection}
			rep, err := p.Push(cmd.Context(), e.LocalPrincipal())
			if err != nil {
				return err
			}
			return printResult(cmd, rep, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "pushed %d specs, %d files, cursor %d\n", rep.Specs, rep.Files, rep.Cursor)
				return err
			})
		},
	})
	return cmd
}
