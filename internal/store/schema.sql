CREATE TABLE IF NOT EXISTS tasks (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  title           TEXT NOT NULL,
  creator_id      TEXT NOT NULL,
  cron            TEXT,
  end_time        TEXT,
  period_end_time TEXT,
  status          TEXT NOT NULL CHECK(status IN ('ACTIVE','COMPLETED')),
  created_at      TEXT NOT NULL,
  completed_at    TEXT,
  version         INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_tasks_pending ON tasks(status, end_time, created_at);

CREATE TABLE IF NOT EXISTS participants (
  task_id   INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  user_id   TEXT NOT NULL,
  reminders TEXT NOT NULL DEFAULT '[]',
  PRIMARY KEY (task_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_participants_user ON participants(user_id, task_id);

CREATE TABLE IF NOT EXISTS completion_records (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id      INTEGER NOT NULL,
  task_title   TEXT NOT NULL,
  completed_by TEXT NOT NULL,
  completed_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_completion_task ON completion_records(task_id, completed_at);

CREATE TABLE IF NOT EXISTS completion_participants (
  record_id INTEGER NOT NULL REFERENCES completion_records(id) ON DELETE CASCADE,
  user_id   TEXT NOT NULL,
  PRIMARY KEY (record_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_cp_user ON completion_participants(user_id, record_id);

CREATE TABLE IF NOT EXISTS reminder_fired (
  task_id         INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  user_id         TEXT NOT NULL,
  period_end_time TEXT NOT NULL,
  minutes_before  INTEGER NOT NULL,
  fired_at        TEXT NOT NULL,
  PRIMARY KEY (task_id, user_id, period_end_time, minutes_before)
);

CREATE TABLE IF NOT EXISTS notifications (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  type       TEXT NOT NULL CHECK(type IN ('TASK_COMPLETED','TASK_DELETED','TASK_REMINDER')),
  to_user_id TEXT NOT NULL,
  text       TEXT NOT NULL,
  task_id    INTEGER NOT NULL,
  sent_at    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_notifications_to ON notifications(to_user_id, id);
