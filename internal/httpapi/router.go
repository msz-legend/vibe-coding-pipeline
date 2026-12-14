package httpapi

import "net/http"

func NewRouter(h *Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/tasks", h.CreateTask)
	mux.HandleFunc("PUT /api/tasks/{id}", h.UpdateTask)
	mux.HandleFunc("DELETE /api/tasks/{id}", h.DeleteTask)
	mux.HandleFunc("POST /api/tasks/{id}/completion", h.CompleteTask)
	mux.HandleFunc("GET /api/users/{userId}/tasks", h.ListTasks)
	mux.HandleFunc("GET /api/dev/notifications", h.DevNotifications)
	mux.HandleFunc("POST /api/dev/reminders/tick", h.DevTick)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"status": "ok"})
	})
	return mux
}
