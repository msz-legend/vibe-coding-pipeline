package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"taskservice/internal/domain"
)

type Repo struct{ db *sql.DB }

func NewRepo(db *sql.DB) *Repo { return &Repo{db: db} }
func (r *Repo) DB() *sql.DB    { return r.db }

func timeStr(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(TimeLayout)
}

func parseTime(s sql.NullString) time.Time {
	if !s.Valid || s.String == "" {
		return time.Time{}
	}
	t, err := time.Parse(TimeLayout, s.String)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}

// --- tasks ---

func (r *Repo) InsertTask(ctx context.Context, tx *sql.Tx, t *domain.Task) error {
	var endTime, periodEnd any
	if !t.EndTime.IsZero() {
		endTime = timeStr(t.EndTime)
		periodEnd = timeStr(t.EndTime)
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO tasks(title,creator_id,cron,end_time,period_end_time,status,created_at,version)
		 VALUES(?,?,?,?,?,?,?,?)`,
		t.Title, t.CreatorID, nullable(t.Cron), endTime, periodEnd, t.Status, timeStr(t.CreatedAt), 0)
	if err != nil {
		return err
	}
	var id int64
	if err := tx.QueryRowContext(ctx, "SELECT last_insert_rowid()").Scan(&id); err != nil {
		return err
	}
	t.ID = fmtInt(id)

	for _, p := range t.Participants {
		rem, _ := json.Marshal(p.Reminders)
		if _, err := tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO participants(task_id,user_id,reminders) VALUES(?,?,?)`,
			id, p.UserID, string(rem)); err != nil {
			return err
		}
	}
	return nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func fmtInt(i int64) string {
	if i == 0 {
		return ""
	}
	const digits = "0123456789"
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = digits[i%10]
		i /= 10
	}
	return string(buf[pos:])
}

func (r *Repo) scanTask(scanner interface{ Scan(...any) error }) (*domain.Task, error) {
	var (
		t                                      domain.Task
		id                                     int64
		cronV, endTime, periodEnd, completedAt sql.NullString
		createdAt                              string
	)
	if err := scanner.Scan(&id, &t.Title, &t.CreatorID, &cronV, &endTime, &periodEnd,
		&t.Status, &createdAt, &completedAt, &t.Version); err != nil {
		return nil, err
	}
	t.ID = fmtInt(id)
	t.Cron = cronV.String
	t.EndTime = parseTime(endTime)
	t.PeriodEndTime = parseTime(periodEnd)
	t.CreatedAt, _ = time.Parse(TimeLayout, createdAt)
	t.CompletedAt = parseTime(completedAt)
	return &t, nil
}

const taskCols = `id,title,creator_id,cron,end_time,period_end_time,status,created_at,completed_at,version`

func (r *Repo) FindTask(ctx context.Context, id string) (*domain.Task, error) {
	t, err := r.scanTask(r.db.QueryRowContext(ctx, `SELECT `+taskCols+` FROM tasks WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.Participants, err = r.loadParticipants(ctx, r.db, id)
	return t, err
}

func (r *Repo) loadParticipants(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, taskID string) ([]domain.Participant, error) {
	rows, err := q.QueryContext(ctx, `SELECT user_id,reminders FROM participants WHERE task_id=? ORDER BY rowid`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Participant
	for rows.Next() {
		var p domain.Participant
		var remJSON string
		if err := rows.Scan(&p.UserID, &remJSON); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(remJSON), &p.Reminders); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repo) UpdateTaskTx(ctx context.Context, tx *sql.Tx, t *domain.Task) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE tasks SET title=?,creator_id=?,cron=?,end_time=?,period_end_time=?,status=?,completed_at=?,version=version+1 WHERE id=?`,
		t.Title, t.CreatorID, nullable(t.Cron), timeStr(t.EndTime), timeStr(t.PeriodEndTime),
		t.Status, timeStr(t.CompletedAt), t.ID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM participants WHERE task_id=?`, t.ID); err != nil {
		return err
	}
	for _, p := range t.Participants {
		rem, _ := json.Marshal(p.Reminders)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO participants(task_id,user_id,reminders) VALUES(?,?,?)`,
			t.ID, p.UserID, string(rem)); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repo) DeleteTaskTx(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE id=?`, id)
	return err
}

// --- completion ---

func (r *Repo) InsertCompletionTx(ctx context.Context, tx *sql.Tx, rec *domain.CompletionRecord) error {
	res, err := tx.ExecContext(ctx,
		`INSERT INTO completion_records(task_id,task_title,completed_by,completed_at) VALUES(?,?,?,?)`,
		rec.TaskID, rec.TaskTitle, rec.CompletedBy, timeStr(rec.CompletedAt))
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	rec.ID = fmtInt(id)
	for _, uid := range rec.ParticipantIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO completion_participants(record_id,user_id) VALUES(?,?)`, id, uid); err != nil {
			return err
		}
	}
	return nil
}

// --- lists ---

// TaskListResult holds one page of tasks and the total count.
type TaskListResult struct {
	Items []domain.Task
	Total int
}

// CompletionListResult holds one page of completion records and the total count.
type CompletionListResult struct {
	Items []domain.CompletionRecord
	Total int
}

func (r *Repo) ListPending(ctx context.Context, userID string, limit, offset int) (TaskListResult, error) {
	var total int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM tasks t
		 JOIN participants p ON p.task_id=t.id
		 WHERE p.user_id=? AND t.status=?`, userID, domain.StatusActive).Scan(&total); err != nil {
		return TaskListResult{}, err
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+taskCols+` FROM tasks t
		 JOIN participants p ON p.task_id=t.id
		 WHERE p.user_id=? AND t.status=?
		 ORDER BY CASE WHEN t.end_time IS NULL THEN 1 ELSE 0 END ASC,
		          t.end_time ASC, t.created_at ASC, t.id ASC
		 LIMIT ? OFFSET ?`, userID, domain.StatusActive, limit, offset)
	if err != nil {
		return TaskListResult{}, err
	}
	defer rows.Close()
	var out TaskListResult
	out.Total = total
	for rows.Next() {
		t, err := r.scanTask(rows)
		if err != nil {
			return TaskListResult{}, err
		}
		out.Items = append(out.Items, *t)
	}
	return out, rows.Err()
}

func (r *Repo) ListCompleted(ctx context.Context, userID string, limit, offset int) (CompletionListResult, error) {
	var total int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM completion_records r
		 JOIN completion_participants cp ON cp.record_id=r.id
		 WHERE cp.user_id=?`, userID).Scan(&total); err != nil {
		return CompletionListResult{}, err
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT r.id,r.task_id,r.task_title,r.completed_by,r.completed_at
		 FROM completion_records r JOIN completion_participants cp ON cp.record_id=r.id
		 WHERE cp.user_id=? ORDER BY r.completed_at ASC, r.id ASC LIMIT ? OFFSET ?`,
		userID, limit, offset)
	if err != nil {
		return CompletionListResult{}, err
	}
	var out CompletionListResult
	out.Total = total
	for rows.Next() {
		var rec domain.CompletionRecord
		var completedAt string
		if err := rows.Scan(&rec.ID, &rec.TaskID, &rec.TaskTitle, &rec.CompletedBy, &completedAt); err != nil {
			rows.Close()
			return CompletionListResult{}, err
		}
		rec.CompletedAt, _ = time.Parse(TimeLayout, completedAt)
		out.Items = append(out.Items, rec)
	}
	// With MaxOpenConns(1) the nested participant query would deadlock while
	// rows is still open, so close first, then enrich each record.
	err = rows.Err()
	rows.Close()
	if err != nil {
		return CompletionListResult{}, err
	}
	for i := range out.Items {
		ids, err := r.loadCompletionParticipants(ctx, r.db, out.Items[i].ID)
		if err != nil {
			return CompletionListResult{}, err
		}
		out.Items[i].ParticipantIDs = ids
	}
	return out, nil
}

func (r *Repo) loadCompletionParticipants(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, recordID string) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT user_id FROM completion_participants WHERE record_id=? ORDER BY rowid`, recordID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// --- reminders ---

// TryFire atomically records a reminder firing. Returns true when this call won
// the right to publish (the key was not present before).
func (r *Repo) TryFire(ctx context.Context, tx *sql.Tx, taskID, userID string, periodEnd time.Time, minutes int, now time.Time) (bool, error) {
	res, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO reminder_fired(task_id,user_id,period_end_time,minutes_before,fired_at) VALUES(?,?,?,?,?)`,
		taskID, userID, timeStr(periodEnd), minutes, timeStr(now))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (r *Repo) ActiveTasksWithEndTime(ctx context.Context) ([]domain.Task, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+taskCols+` FROM tasks WHERE status=? AND end_time IS NOT NULL`, domain.StatusActive)
	if err != nil {
		return nil, err
	}
	var out []domain.Task
	for rows.Next() {
		t, err := r.scanTask(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, *t)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	// Load participants only after rows is closed: the DB has a single
	// connection and a nested query here would block forever.
	for i := range out {
		ps, err := r.loadParticipants(ctx, r.db, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Participants = ps
	}
	return out, nil
}
