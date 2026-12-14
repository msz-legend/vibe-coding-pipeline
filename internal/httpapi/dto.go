package httpapi

import (
	"time"

	"taskservice/internal/domain"
)

type participantInput struct {
	UserID    string `json:"userId"`
	Reminders []int  `json:"reminders"`
}

type taskRequest struct {
	Title        string              `json:"title"`
	EndTime      string              `json:"endTime"`
	Cron         string              `json:"cron"`
	Participants *[]participantInput `json:"participants"`
}

type taskResponse struct {
	ID           string             `json:"id"`
	Title        string             `json:"title"`
	CreatorID    string             `json:"creatorId"`
	Participants []participantInput `json:"participants"`
	EndTime      string             `json:"endTime,omitempty"`
	Cron         string             `json:"cron,omitempty"`
	Status       string             `json:"status"`
	CreatedAt    string             `json:"createdAt"`
	CompletedAt  string             `json:"completedAt,omitempty"`
}

func toTaskResponse(t *domain.Task) taskResponse {
	ps := make([]participantInput, 0, len(t.Participants))
	for _, p := range t.Participants {
		ps = append(ps, participantInput{UserID: p.UserID, Reminders: nonNil(p.Reminders)})
	}
	r := taskResponse{
		ID: t.ID, Title: t.Title, CreatorID: t.CreatorID,
		Participants: ps, Cron: t.Cron, Status: t.Status,
		CreatedAt: t.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
	if !t.EndTime.IsZero() {
		r.EndTime = t.EndTime.UTC().Format(time.RFC3339Nano)
	}
	if !t.CompletedAt.IsZero() {
		r.CompletedAt = t.CompletedAt.UTC().Format(time.RFC3339Nano)
	}
	return r
}

func nonNil(in []int) []int {
	if in == nil {
		return []int{}
	}
	return in
}

type completionResponse struct {
	ID             string    `json:"id"`
	TaskID         string    `json:"taskId"`
	TaskTitle      string    `json:"taskTitle"`
	CompletedBy    string    `json:"completedBy"`
	CompletedAt    time.Time `json:"completedAt"`
	ParticipantIDs []string  `json:"participantIds"`
	NextEndTime    string    `json:"nextEndTime,omitempty"`
}

type listResponse struct {
	Items  []taskResponse `json:"items"`
	Total  int            `json:"total"`
	Limit  int            `json:"limit"`
	Offset int            `json:"offset"`
}

type completedListResponse struct {
	Items  []completionResponse `json:"items"`
	Total  int                  `json:"total"`
	Limit  int                  `json:"limit"`
	Offset int                  `json:"offset"`
}

type notificationView struct {
	Type     string    `json:"type"`
	ToUserID string    `json:"toUserId"`
	Text     string    `json:"text"`
	TaskID   string    `json:"taskId"`
	SentAt   time.Time `json:"sentAt"`
}

type errorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
