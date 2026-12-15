package stores

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func NewPostgresJobStore(connURL string) (*SQLJobStore, error) {
	return NewSQLJobStore("pgx", connURL)
}

func NewSQLJobStore(driver, dsn string) (*SQLJobStore, error) {
	tuning, err := SQLTuningFromEnv()
	if err != nil {
		return nil, err
	}
	db, err := openSQL(driver, dsn, tuning)
	if err != nil {
		return nil, err
	}
	s, err := NewSQLJobStoreWithDB(db, driver, tuning)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// NewSQLJobStoreWithDB builds the store on a caller-owned pool
// (see NewSQLClusterStoreWithDB).
func NewSQLJobStoreWithDB(db *sql.DB, driver string, tuning SQLTuning) (*SQLJobStore, error) {
	s := &SQLJobStore{driver: driver, db: db, tuning: tuning, shared: true}
	ctx, cancel := context.WithTimeout(context.Background(), tuning.pingTimeout())
	defer cancel()
	if err := s.migrate(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SQLJobStore) isMySQL() bool {
	return s.driver == "mysql"
}

func (s *SQLJobStore) migrate(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS jobs (
			id TEXT PRIMARY KEY,
			cluster TEXT NOT NULL,
			username TEXT NOT NULL,
			subject TEXT NOT NULL,
			action TEXT NOT NULL,
			state TEXT NOT NULL,
			payload JSONB NOT NULL,
			created_at TIMESTAMPTZ NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_created_at ON jobs (created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_cluster ON jobs (cluster)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_state ON jobs (state)`,
		`CREATE TABLE IF NOT EXISTS job_groups (
			job_id TEXT NOT NULL,
			group_name TEXT NOT NULL,
			PRIMARY KEY (job_id, group_name)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_job_groups_group ON job_groups (group_name)`,
	}

	if s.isMySQL() {
		stmts = []string{
			`CREATE TABLE IF NOT EXISTS jobs (
				id VARCHAR(255) PRIMARY KEY,
				cluster VARCHAR(255) NOT NULL,
				username VARCHAR(255) NOT NULL,
				subject VARCHAR(512) NOT NULL,
				action VARCHAR(64) NOT NULL,
				state VARCHAR(32) NOT NULL,
				payload LONGTEXT NOT NULL,
				created_at TIMESTAMP NOT NULL,
				INDEX idx_jobs_created_at (created_at),
				INDEX idx_jobs_cluster (cluster(128)),
				INDEX idx_jobs_state (state)
			)`,
			`CREATE TABLE IF NOT EXISTS job_groups (
				job_id VARCHAR(255) NOT NULL,
				group_name VARCHAR(255) NOT NULL,
				PRIMARY KEY (job_id, group_name),
				INDEX idx_job_groups_group (group_name(128))
			)`,
		}
	}

	for _, ddl := range stmts {
		if _, err := s.db.ExecContext(ctx, ddl); err != nil {
			return fmt.Errorf("migrate %s jobs schema: %w", s.driver, err)
		}
	}
	return nil
}

func escapeLike(v string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(v)
}

// whereClause builds the WHERE conditions (+args) for a JobFilter.
// Placeholder numbering follows argument order: each placeholder is
// captured BEFORE its argument is appended (appending first would
// skip a $n, which Postgres rejects with 42P18).
func (s *SQLJobStore) whereClause(filter model.JobFilter) (string, []any) {
	conds := []string{}
	args := []any{}
	next := func() string {
		return placeholderFor(s.driver, len(args)+1)
	}
	// MySQL treats backslash as a string escape, so its ESCAPE literal
	// needs a doubled backslash; Postgres (standard-conforming
	// strings) takes a single one.
	escapeClause := `ESCAPE '\'`
	if s.isMySQL() {
		escapeClause = `ESCAPE '\\'`
	}
	if filter.Cluster != "" {
		ph := next()
		args = append(args, "%"+escapeLike(filter.Cluster)+"%")
		conds = append(conds, fmt.Sprintf("cluster LIKE %s %s", ph, escapeClause))
	}
	if filter.User != "" {
		like := "%" + escapeLike(filter.User) + "%"
		phUser := next()
		args = append(args, like)
		phSubject := next()
		args = append(args, like)
		conds = append(conds, fmt.Sprintf("(username LIKE %s %s OR subject LIKE %s %s)", phUser, escapeClause, phSubject, escapeClause))
	}
	if filter.State != "" {
		ph := next()
		args = append(args, filter.State)
		conds = append(conds, fmt.Sprintf("state = %s", ph))
	}
	if filter.From != nil {
		ph := next()
		args = append(args, filter.From.UTC())
		conds = append(conds, fmt.Sprintf("created_at >= %s", ph))
	}
	if filter.To != nil {
		ph := next()
		args = append(args, filter.To.UTC())
		conds = append(conds, fmt.Sprintf("created_at < %s", ph))
	}
	if len(filter.Subjects) > 0 || len(filter.Groups) > 0 {
		inList := func(vals []string) string {
			phs := make([]string, 0, len(vals))
			for _, v := range vals {
				ph := next()
				args = append(args, v)
				phs = append(phs, ph)
			}
			return strings.Join(phs, ",")
		}
		var vis []string
		if len(filter.Subjects) > 0 {
			vis = append(vis, fmt.Sprintf("subject IN (%s)", inList(filter.Subjects)))
		}
		if len(filter.Groups) > 0 {
			vis = append(vis, fmt.Sprintf("id IN (SELECT job_id FROM job_groups WHERE group_name IN (%s))", inList(filter.Groups)))
		}
		conds = append(conds, "("+strings.Join(vis, " OR ")+")")
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func (s *SQLJobStore) List(parentCtx context.Context, filter model.JobFilter, limit, offset int) ([]model.JobRecord, int, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	where, args := s.whereClause(filter)

	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM jobs"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count jobs from %s store: %w", s.driver, err)
	}

	orderCol := "created_at"
	switch filter.Sort {
	case "cluster":
		orderCol = "cluster"
	case "user":
		orderCol = "username"
	case "action":
		orderCol = "action"
	case "state":
		orderCol = "state"
	}
	dir := "DESC"
	if !filter.Desc {
		dir = "ASC"
	}
	// limit<=0 means the documented default page, never unlimited.
	if limit <= 0 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	query := fmt.Sprintf("SELECT payload FROM jobs%s ORDER BY %s %s, created_at DESC, id DESC", where, orderCol, dir)
	query += fmt.Sprintf(" LIMIT %s OFFSET %s", placeholderFor(s.driver, len(args)+1), placeholderFor(s.driver, len(args)+2))
	args = append(args, limit, offset)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("query jobs from %s store: %w", s.driver, err)
	}
	defer rows.Close()

	res := make([]model.JobRecord, 0)
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, 0, fmt.Errorf("scan job row: %w", err)
		}
		var rec model.JobRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, 0, fmt.Errorf("unmarshal job payload: %w", err)
		}
		res = append(res, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate job rows: %w", err)
	}
	return res, total, nil
}

func (s *SQLJobStore) GetByID(parentCtx context.Context, id string) (model.JobRecord, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`SELECT payload FROM jobs WHERE id = %s`, placeholderFor(s.driver, 1))
	var raw []byte
	if err := s.db.QueryRowContext(ctx, query, id).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return model.JobRecord{}, fmt.Errorf("%w: %q", ErrJobNotFound, id)
		}
		return model.JobRecord{}, fmt.Errorf("get job from %s store: %w", s.driver, err)
	}
	var rec model.JobRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return model.JobRecord{}, fmt.Errorf("unmarshal job payload: %w", err)
	}
	return rec, nil
}

func (s *SQLJobStore) Upsert(parentCtx context.Context, rec model.JobRecord) error {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	if rec.StartedAt.IsZero() {
		rec.StartedAt = time.Now().UTC()
	} else {
		rec.StartedAt = rec.StartedAt.UTC()
	}

	raw, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("marshal job record: %w", err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin job upsert transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if s.isMySQL() {
		_, err = tx.ExecContext(ctx,
			`INSERT INTO jobs (id, cluster, username, subject, action, state, payload, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			 ON DUPLICATE KEY UPDATE cluster = VALUES(cluster), username = VALUES(username), subject = VALUES(subject), action = VALUES(action), state = VALUES(state), payload = VALUES(payload)`,
			rec.ID, rec.Cluster, rec.User, rec.Subject, rec.Action, rec.State, string(raw), rec.StartedAt,
		)
	} else {
		_, err = tx.ExecContext(ctx,
			`INSERT INTO jobs (id, cluster, username, subject, action, state, payload, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			 ON CONFLICT (id) DO UPDATE SET cluster = EXCLUDED.cluster, username = EXCLUDED.username, subject = EXCLUDED.subject, action = EXCLUDED.action, state = EXCLUDED.state, payload = EXCLUDED.payload`,
			rec.ID, rec.Cluster, rec.User, rec.Subject, rec.Action, rec.State, raw, rec.StartedAt,
		)
	}
	if err != nil {
		return err
	}

	// Replace the job's group snapshot (visibility scoping).
	if _, err := tx.ExecContext(ctx,
		fmt.Sprintf(`DELETE FROM job_groups WHERE job_id = %s`, placeholderFor(s.driver, 1)), rec.ID); err != nil {
		return fmt.Errorf("clear job groups: %w", err)
	}
	insertGroup := fmt.Sprintf(`INSERT INTO job_groups (job_id, group_name) VALUES (%s, %s)`,
		placeholderFor(s.driver, 1), placeholderFor(s.driver, 2))
	for _, g := range rec.Groups {
		if strings.TrimSpace(g) == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, insertGroup, rec.ID, g); err != nil {
			return fmt.Errorf("insert job group %q: %w", g, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit job upsert: %w", err)
	}
	return nil
}

func (s *SQLJobStore) Prune(parentCtx context.Context, before time.Time) (int, error) {
	ctx, cancel := context.WithTimeout(parentCtx, s.tuning.queryTimeout())
	defer cancel()

	query := fmt.Sprintf(`DELETE FROM jobs WHERE created_at < %s`, placeholderFor(s.driver, 1))
	res, err := s.db.ExecContext(ctx, query, before.UTC())
	if err != nil {
		return 0, fmt.Errorf("prune jobs from %s store: %w", s.driver, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, nil // some drivers can't report affected rows; prune still succeeded
	}
	return int(n), nil
}

func (s *SQLJobStore) Close() error {
	if s.db != nil && !s.shared {
		return s.db.Close()
	}
	return nil
}
