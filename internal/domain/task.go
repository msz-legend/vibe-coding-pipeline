package domain

import "time"

const (
	StatusActive    = "ACTIVE"
	StatusCompleted = "COMPLETED"
)

type Participant struct {
	UserID    string
	Reminders []int // minutes before end time, each in [0, 20160]
}

type Task struct {
	ID            string
	Title         string
	CreatorID     string
	Cron          string    // empty = normal task
	EndTime       time.Time // zero = no end time
	PeriodEndTime time.Time // snapshot used in reminder dedup key
	Status        string
	CreatedAt     time.Time
	CompletedAt   time.Time // zero until completed
	Participants  []Participant
	Version       int
}

type CompletionRecord struct {
	ID             string
	TaskID         string
	TaskTitle      string
	CompletedBy    string
	CompletedAt    time.Time
	ParticipantIDs []string
}

type NotificationType string

const (
	TypeCompleted NotificationType = "TASK_COMPLETED"
	TypeDeleted   NotificationType = "TASK_DELETED"
	TypeReminder  NotificationType = "TASK_REMINDER"
)

type NotificationMessage struct {
	Type     NotificationType
	ToUserID string
	Text     string
	TaskID   string
	SentAt   time.Time
}
