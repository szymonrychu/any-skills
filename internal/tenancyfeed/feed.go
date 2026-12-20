// Package tenancyfeed follows the projects feed of any-agents and swaps the
// console projects in as tenants on top of the declared ones.
package tenancyfeed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/szymonrychu/any-skills/internal/config"
)

const maxBody = 1 << 20

type Options struct {
	URL       string
	TokenFile string
	Every     time.Duration
	Stale     time.Duration
	Groups    []string
	Reserved  []string
	Declared  []config.TenantConfig
	Swap      func([]config.TenantConfig)
	Client    *http.Client
	Now       func() time.Time
	Log       *slog.Logger
}

type Follower struct {
	o        Options
	lastGood time.Time
	current  []string
}

func New(o Options) *Follower {
	if o.Client == nil {
		o.Client = &http.Client{Timeout: 10 * time.Second}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Follower{o: o, lastGood: o.Now()}
}

func (f *Follower) Run(ctx context.Context) {
	f.Poll(ctx)
	t := time.NewTicker(f.o.Every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			f.Poll(ctx)
		}
	}
}

func (f *Follower) Poll(ctx context.Context) {
	ids, err := f.fetch(ctx)
	if err != nil {
		f.o.Log.Warn("projects feed poll failed", "err", err)
		if len(f.current) > 0 && f.o.Now().Sub(f.lastGood) > f.o.Stale {
			f.apply(nil)
		}
		return
	}
	f.lastGood = f.o.Now()
	f.apply(f.accept(ids))
}

func (f *Follower) accept(ids []string) []string {
	var out []string
	for _, id := range ids {
		if config.CheckTenant(id) != nil || slices.Contains(f.o.Reserved, id) ||
			slices.ContainsFunc(f.o.Declared, func(t config.TenantConfig) bool { return t.Name == id }) {
			continue
		}
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func (f *Follower) apply(ids []string) {
	if slices.Equal(ids, f.current) {
		return
	}
	list := slices.Clone(f.o.Declared)
	for _, id := range ids {
		list = append(list, config.TenantConfig{Name: id, Groups: slices.Clone(f.o.Groups)})
	}
	f.o.Swap(list)
	f.current = ids
	f.o.Log.Info("projects feed tenants changed", "tenants", len(ids))
}

func (f *Follower) fetch(ctx context.Context) ([]string, error) {
	raw, err := os.ReadFile(f.o.TokenFile)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return nil, errors.New("token file is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.o.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := f.o.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("feed answered %d", resp.StatusCode)
	}
	var body struct {
		Projects map[string]json.RawMessage `json:"projects"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&body); err != nil {
		return nil, fmt.Errorf("feed body: %w", err)
	}
	if body.Projects == nil {
		return nil, errors.New("feed body has no projects")
	}
	ids := make([]string, 0, len(body.Projects))
	for id := range body.Projects {
		ids = append(ids, id)
	}
	return ids, nil
}
