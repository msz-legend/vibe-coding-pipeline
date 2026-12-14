package httpapi

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"taskservice/internal/domain"
	"taskservice/internal/service"
)

type Handler struct {
	svc       *service.TaskService
	publisher interface {
		List() []domain.NotificationMessage
	}
}

func NewHandler(svc *service.TaskService, publisher interface {
	List() []domain.NotificationMessage
}) *Handler {
	return &Handler{svc: svc, publisher: publisher}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var appErr *domain.AppError
	if errors.As(err, &appErr) {
		var status, code string
		switch {
		case errors.Is(appErr.Kind, domain.ErrValidation):
			status, code = "400", "E400_VALIDATION"
		case errors.Is(appErr.Kind, domain.ErrForbidden):
			status, code = "403", "E403_FORBIDDEN"
		case errors.Is(appErr.Kind, domain.ErrNotFound):
			status, code = "404", "E404_NOT_FOUND"
		case errors.Is(appErr.Kind, domain.ErrConflict):
			status, code = "409", "E409_CONFLICT"
		default:
			status, code = "500", "E500_INTERNAL"
		}
		n, _ := strconv.Atoi(status)
		writeJSON(w, n, errorResponse{Code: code, Message: appErr.Message})
		return
	}
	log.Printf("internal error: %v", err)
	writeJSON(w, 500, errorResponse{Code: "E500_INTERNAL", Message: "internal error"})
}

func decodeTask(r *http.Request) (service.TaskInput, error) {
	var req taskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return service.TaskInput{}, domain.Validation("invalid JSON body")
	}
	var in service.TaskInput
	in.Title = req.Title
	in.Cron = req.Cron
	if req.EndTime != "" {
		t, err := time.Parse(time.RFC3339, req.EndTime)
		if err != nil {
			return in, domain.Validation("endTime must be RFC3339")
		}
		in.EndTime = t.UTC()
	}
	if req.Participants != nil {
		in.ParticipantsSet = true
		for _, p := range *req.Participants {
			in.Participants = append(in.Participants, domain.Participant{UserID: p.UserID, Reminders: nonNil(p.Reminders)})
		}
	}
	return in, nil
}

func (h *Handler) CreateTask(w http.ResponseWriter, r *http.Request) {
	in, err := decodeTask(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	t, err := h.svc.Create(r.Context(), in, r.Header.Get("X-User-Id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 201, toTaskResponse(t))
}

func (h *Handler) UpdateTask(w http.ResponseWriter, r *http.Request) {
	in, err := decodeTask(r)
	if err != nil {
		writeErr(w, err)
		return
	}
	t, err := h.svc.Update(r.Context(), r.PathValue("id"), in, r.Header.Get("X-User-Id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, toTaskResponse(t))
}

func (h *Handler) DeleteTask(w http.ResponseWriter, r *http.Request) {
	err := h.svc.Delete(r.Context(), r.PathValue("id"), r.Header.Get("X-User-Id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	w.WriteHeader(204)
}

func (h *Handler) CompleteTask(w http.ResponseWriter, r *http.Request) {
	rec, nextEnd, err := h.svc.Complete(r.Context(), r.PathValue("id"), r.Header.Get("X-User-Id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	out := completionResponse{
		ID: rec.ID, TaskID: rec.TaskID, TaskTitle: rec.TaskTitle,
		CompletedBy: rec.CompletedBy, CompletedAt: rec.CompletedAt,
		ParticipantIDs: nonNilStrings(rec.ParticipantIDs),
	}
	if !nextEnd.IsZero() {
		out.NextEndTime = nextEnd.UTC().Format(time.RFC3339Nano)
	}
	writeJSON(w, 200, out)
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func paging(r *http.Request) (int, int) {
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit <= 0 {
		limit = 50
	} else if limit > 200 {
		limit = 200
	}
	offset, err := strconv.Atoi(r.URL.Query().Get("offset"))
	if err != nil || offset < 0 {
		offset = 0
	}
	return limit, offset
}

func (h *Handler) ListTasks(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("userId")
	limit, offset := paging(r)
	switch r.URL.Query().Get("status") {
	case "pending":
		res, err := h.svc.ListPending(r.Context(), userID, limit, offset)
		if err != nil {
			writeErr(w, err)
			return
		}
		items := make([]taskResponse, 0, len(res.Items))
		for i := range res.Items {
			items = append(items, toTaskResponse(&res.Items[i]))
		}
		writeJSON(w, 200, listResponse{Items: items, Total: res.Total, Limit: limit, Offset: offset})
	case "completed":
		res, err := h.svc.ListCompleted(r.Context(), userID, limit, offset)
		if err != nil {
			writeErr(w, err)
			return
		}
		items := make([]completionResponse, 0, len(res.Items))
		for _, rec := range res.Items {
			items = append(items, completionResponse{
				ID: rec.ID, TaskID: rec.TaskID, TaskTitle: rec.TaskTitle,
				CompletedBy: rec.CompletedBy, CompletedAt: rec.CompletedAt,
				ParticipantIDs: nonNilStrings(rec.ParticipantIDs),
			})
		}
		writeJSON(w, 200, completedListResponse{Items: items, Total: res.Total, Limit: limit, Offset: offset})
	default:
		writeErr(w, domain.Validation("status must be pending or completed"))
	}
}

func (h *Handler) DevNotifications(w http.ResponseWriter, r *http.Request) {
	msgs := h.publisher.List()
	views := make([]notificationView, 0, len(msgs))
	for _, m := range msgs {
		views = append(views, notificationView{
			Type: string(m.Type), ToUserID: m.ToUserID, Text: m.Text,
			TaskID: m.TaskID, SentAt: m.SentAt,
		})
	}
	writeJSON(w, 200, struct {
		Items []notificationView `json:"items"`
	}{Items: views})
}

func (h *Handler) DevTick(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	var body struct {
		Now string `json:"now"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if body.Now != "" {
		t, err := time.Parse(time.RFC3339, body.Now)
		if err != nil {
			writeErr(w, domain.Validation("now must be RFC3339"))
			return
		}
		now = t.UTC()
	}
	if err := h.svc.Tick(r.Context(), now); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "ok"})
}
