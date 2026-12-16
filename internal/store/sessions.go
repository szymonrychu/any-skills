package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/szymonrychu/any-skills/internal/oidcsession"
)

// Sessions is the store of the web UI's browser sessions (ui_sessions). The
// table has no tenant: a session exists before a tenant is chosen. It is no
// part of BackupTables, so neither a backup nor a tenant purge touches it.
// Every write compares on the version in one statement, so replicas share a
// session without a lock held over a network call.
type Sessions struct{ s *Store }

var _ oidcsession.Store = Sessions{}

// Sessions is the oidcsession.Store over this database.
func (s *Store) Sessions() Sessions { return Sessions{s} }

// ms is a time as unix milliseconds, 0 for none.
func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMS(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v)
}

func (q Sessions) exec(ctx context.Context, query string, args ...any) (int64, error) {
	var n int64
	err := q.s.Tx(ctx, func(tx *Tx) (err error) { n, err = tx.exec(ctx, query, args...); return })
	return n, err
}

func (q Sessions) Create(ctx context.Context, r oidcsession.Record) error {
	_, err := q.exec(ctx, `INSERT INTO ui_sessions (id, version, data, refresh_at, expires_at, ends_at, lease_until, ended_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Version, r.Data, ms(r.RefreshAt), ms(r.ExpiresAt), ms(r.EndsAt), ms(r.LeaseUntil), ms(r.EndedAt))
	return err
}

func (q Sessions) Get(ctx context.Context, id string) (oidcsession.Record, bool, error) {
	var r oidcsession.Record
	var refresh, expires, ends, lease, ended int64
	err := q.s.Read(ctx, func(tx *Tx) error {
		return tx.row(ctx, `SELECT id, version, data, refresh_at, expires_at, ends_at, lease_until, ended_at FROM ui_sessions WHERE id = ?`, id).
			Scan(&r.ID, &r.Version, &r.Data, &refresh, &expires, &ends, &lease, &ended)
	})
	if err == sql.ErrNoRows {
		return oidcsession.Record{}, false, nil
	}
	if err != nil {
		return oidcsession.Record{}, false, err
	}
	r.RefreshAt, r.ExpiresAt, r.EndsAt, r.LeaseUntil, r.EndedAt = fromMS(refresh), fromMS(expires), fromMS(ends), fromMS(lease), fromMS(ended)
	return r, true, nil
}

func (q Sessions) Lease(ctx context.Context, id string, version int64, now, until time.Time) (bool, error) {
	n, err := q.exec(ctx, `UPDATE ui_sessions SET lease_until = ? WHERE id = ? AND version = ? AND ended_at = 0 AND lease_until <= ?`,
		ms(until), id, version, ms(now))
	return n == 1, err
}

func (q Sessions) Save(ctx context.Context, r oidcsession.Record) (bool, error) {
	n, err := q.exec(ctx, `UPDATE ui_sessions SET data = ?, version = version + 1, refresh_at = ?, expires_at = ?, ends_at = ?, lease_until = 0
		WHERE id = ? AND version = ? AND ended_at = 0`, r.Data, ms(r.RefreshAt), ms(r.ExpiresAt), ms(r.EndsAt), r.ID, r.Version)
	return n == 1, err
}

func (q Sessions) End(ctx context.Context, id string, version int64, at time.Time, data string) (bool, error) {
	n, err := q.exec(ctx, `UPDATE ui_sessions SET data = ?, version = version + 1, ended_at = ?, lease_until = 0
		WHERE id = ? AND version = ? AND ended_at = 0`, data, ms(at), id, version)
	return n == 1, err
}

func (q Sessions) Delete(ctx context.Context, id string) error {
	_, err := q.exec(ctx, `DELETE FROM ui_sessions WHERE id = ?`, id)
	return err
}

func (q Sessions) Purge(ctx context.Context, before time.Time) error {
	_, err := q.exec(ctx, `DELETE FROM ui_sessions WHERE (ended_at > 0 AND ended_at < ?) OR (ends_at > 0 AND ends_at < ?)`, ms(before), ms(before))
	return err
}
