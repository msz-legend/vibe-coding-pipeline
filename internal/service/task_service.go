package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	cronsched "taskservice/internal/cron"
	"taskservice/internal/domain"
	"taskservice/internal/notify"
	"taskservice/internal/store"
)

const MaxMinutesBefore = 20160 // 14 days

type TaskService struct {
	repo      *store.Repo
	publisher notify.Publisher
}

func New(repo *store.Repo, publisher notify.Publisher) *TaskService {
	return &TaskService{repo: repo, publisher: publisher}
}
func (s *TaskService) Repo() *store.Repo { return s.repo }

type TaskInput struct {
	Title           string
	EndTime         time.Time
	Cron            string
	Participants    []domain.Participant // nil = omitted (creator only)
	ParticipantsSet bool                 // true when the field was present in JSON
}

// validate enforces AC-1.3. Participants non-nil-but-empty is rejected; nil means omitted.
func (s *TaskService) validate(in TaskInput) error {
	if strings.TrimSpace(in.Title) == "" {
		return domain.Validation("title must not be blank")
	}
	if in.ParticipantsSet && len(in.Participants) == 0 {
		return domain.Validation("participants must not be empty")
	}
	if in.Cron != "" {
		if _, err := cronsched.Parse(in.Cron); err != nil {
			return domain.Validation("invalid cron: " + err.Error())
		}
	}
	if !in.EndTime.IsZero() && !in.EndTime.After(time.Now().UTC()) {
		return domain.Validation("endTime must be a future instant")
	}
	for _, p := range in.Participants {
		if p.UserID == "" {
			return domain.Validation("participant userId must not be blank")
		}
		// A cron task gets its period end computed at creation/update time, so it
		// is a valid reminder anchor even when the client omits endTime.
		if in.EndTime.IsZero() && in.Cron == "" && len(p.Reminders) > 0 {
			return domain.Validation("reminders require an endTime or a cron expression")
		}
		for _, m := range p.Reminders {
			if m < 0 || m > MaxMinutesBefore {
				return domain.Validation("minutesBefore must be in [0, 20160]")
			}
		}
	}
	return nil
}

// mergeCreator de-duplicates by user_id and unions reminders, creator first.
func mergeCreator(parts []domain.Participant, creator string) []domain.Participant {
	byUser := make(map[string][]int)
	order := []string{creator}
	for _, p := range parts {
		if _, seen := byUser[p.UserID]; !seen {
			order = append(order, p.UserID)
		}
		byUser[p.UserID] = append(byUser[p.UserID], p.Reminders...)
	}
	if _, seen := byUser[creator]; !seen {
		byUser[creator] = nil
	}
	out := make([]domain.Participant, 0, len(order))
	for _, uid := range order {
		set := map[int]bool{}
		for _, m := range byUser[uid] {
			set[m] = true
		}
		rem := make([]int, 0, len(set))
		for m := range set {
			rem = append(rem, m)
		}
		sort.Ints(rem)
		out = append(out, domain.Participant{UserID: uid, Reminders: rem})
	}
	return out
}

func (s *TaskService) Create(ctx context.Context, in TaskInput, creator string) (*domain.Task, error) {
	if creator == "" {
		return nil, domain.Validation("X-User-Id header is required")
	}
	if err := s.validate(in); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	t := &domain.Task{
		Title:        in.Title,
		CreatorID:    creator,
		Cron:         in.Cron,
		EndTime:      in.EndTime,
		Status:       domain.StatusActive,
		CreatedAt:    now,
		Participants: mergeCreator(in.Participants, creator),
	}
	if in.Cron != "" {
		if in.EndTime.IsZero() {
			// D-5: a recurring task gets its first period end at creation time.
			next, err := cronsched.Next(in.Cron, now)
			if err != nil {
				return nil, domain.Validation("invalid cron: " + err.Error())
			}
			t.EndTime = next
			t.PeriodEndTime = next
		} else {
			t.PeriodEndTime = in.EndTime
		}
	}

	tx, err := s.repo.DB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := s.repo.InsertTask(ctx, tx, t); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return t, nil
}

func (s *TaskService) Find(ctx context.Context, id string) (*domain.Task, error) {
	t, err := s.repo.FindTask(ctx, id)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, domain.NotFound("task not found: " + id)
	}
	return t, nil
}

func (s *TaskService) Update(ctx context.Context, id string, in TaskInput, operator string) (*domain.Task, error) {
	if operator == "" {
		return nil, domain.Validation("X-User-Id header is required")
	}
	t, err := s.Find(ctx, id)
	if err != nil {
		return nil, err
	}
	if t.CreatorID != operator {
		return nil, domain.Forbidden("only creator can update task")
	}
	if err := s.validate(in); err != nil {
		return nil, err
	}
	t.Title = in.Title
	t.Cron = in.Cron
	t.EndTime = in.EndTime
	t.Participants = mergeCreator(in.Participants, operator)
	if !in.EndTime.IsZero() {
		t.PeriodEndTime = in.EndTime // changing endTime starts a new period
	} else if in.Cron != "" {
		next, err := cronsched.Next(in.Cron, time.Now().UTC())
		if err != nil {
			return nil, domain.Validation("invalid cron: " + err.Error())
		}
		t.EndTime = next
		t.PeriodEndTime = next
	}
	tx, err := s.repo.DB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := s.repo.UpdateTaskTx(ctx, tx, t); err != nil {
		return nil, err
	}
	return t, tx.Commit()
}

func (s *TaskService) Delete(ctx context.Context, id, operator string) error {
	if operator == "" {
		return domain.Validation("X-User-Id header is required")
	}
	t, err := s.Find(ctx, id)
	if err != nil {
		return err
	}
	if t.CreatorID != operator {
		return domain.Forbidden("only creator can delete task")
	}
	tx, err := s.repo.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.repo.DeleteTaskTx(ctx, tx, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, p := range t.Participants {
		if p.UserID == operator {
			continue
		}
		_ = s.publisher.Publish(ctx, domain.NotificationMessage{
			Type: domain.TypeDeleted, ToUserID: p.UserID,
			Text: notify.Deleted(t.Title), TaskID: t.ID, SentAt: time.Now().UTC(),
		})
	}
	return nil
}

func (s *TaskService) Complete(ctx context.Context, id, operator string) (*domain.CompletionRecord, time.Time, error) {
	if operator == "" {
		return nil, time.Time{}, domain.Validation("X-User-Id header is required")
	}
	t, err := s.Find(ctx, id)
	if err != nil {
		return nil, time.Time{}, err
	}
	isParticipant := false
	for _, p := range t.Participants {
		if p.UserID == operator {
			isParticipant = true
			break
		}
	}
	if !isParticipant {
		return nil, time.Time{}, domain.Forbidden("only participants can complete task")
	}
	if t.Status == domain.StatusCompleted {
		return nil, time.Time{}, domain.Conflict("task already completed")
	}

	now := time.Now().UTC()
	ids := make([]string, 0, len(t.Participants))
	for _, p := range t.Participants {
		ids = append(ids, p.UserID)
	}
	rec := &domain.CompletionRecord{
		TaskID: t.ID, TaskTitle: t.Title, CompletedBy: operator,
		CompletedAt: now, ParticipantIDs: ids,
	}
	var nextEnd time.Time

	tx, err := s.repo.DB().BeginTx(ctx, nil)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer tx.Rollback()
	if err := s.repo.InsertCompletionTx(ctx, tx, rec); err != nil {
		return nil, time.Time{}, err
	}
	if t.Cron != "" {
		// Advance to the NEXT period, not cron.Next(now): if a participant
		// completes before the current period ends, cron.Next(now) would return
		// the same period and allow duplicate completions for it.
		from := t.PeriodEndTime
		if from.IsZero() {
			from = t.EndTime
		}
		if from.IsZero() {
			from = now
		}
		nextEnd, err = cronsched.Next(t.Cron, from)
		if err != nil {
			return nil, time.Time{}, err
		}
		t.EndTime = nextEnd
		t.PeriodEndTime = nextEnd
	} else {
		t.Status = domain.StatusCompleted
		t.CompletedAt = now
	}
	if err := s.repo.UpdateTaskTx(ctx, tx, t); err != nil {
		return nil, time.Time{}, err
	}
	if err := tx.Commit(); err != nil {
		return nil, time.Time{}, err
	}
	_ = s.publisher.Publish(ctx, domain.NotificationMessage{
		Type: domain.TypeCompleted, ToUserID: t.CreatorID,
		Text: notify.Completed(operator, t.Title), TaskID: t.ID, SentAt: now,
	})
	return rec, nextEnd, nil
}

func (s *TaskService) ListPending(ctx context.Context, userID string, limit, offset int) (store.TaskListResult, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	return s.repo.ListPending(ctx, userID, limit, offset)
}

func (s *TaskService) ListCompleted(ctx context.Context, userID string, limit, offset int) (store.CompletionListResult, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	return s.repo.ListCompleted(ctx, userID, limit, offset)
}

// Tick fires due reminders. Key = (taskID, userID, periodEndTime, minutesBefore).
func (s *TaskService) Tick(ctx context.Context, now time.Time) error {
	now = now.UTC()
	tasks, err := s.repo.ActiveTasksWithEndTime(ctx)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		periodEnd := t.PeriodEndTime
		if periodEnd.IsZero() {
			periodEnd = t.EndTime
		}
		for _, p := range t.Participants {
			for _, minutes := range p.Reminders {
				threshold := periodEnd.Add(-time.Duration(minutes) * time.Minute)
				if now.Before(threshold) {
					continue
				}
				tx, err := s.repo.DB().BeginTx(ctx, nil)
				if err != nil {
					return err
				}
				won, err := s.repo.TryFire(ctx, tx, t.ID, p.UserID, periodEnd, minutes, now)
				if err != nil {
					tx.Rollback()
					return err
				}
				if err := tx.Commit(); err != nil {
					return err
				}
				if won {
					_ = s.publisher.Publish(ctx, domain.NotificationMessage{
						Type: domain.TypeReminder, ToUserID: p.UserID,
						Text: notify.Reminder(t.Title), TaskID: t.ID, SentAt: now,
					})
				}
			}
		}
	}
	return nil
}

// helpers used by tests
func MarshalReminders(r []int) string {
	b, _ := json.Marshal(r)
	return string(b)
}

var _ = errors.Is
var _ = sql.ErrNoRows
