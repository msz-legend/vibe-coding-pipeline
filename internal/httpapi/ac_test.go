package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"taskservice/internal/cron"
	"taskservice/internal/httpapi"
	"taskservice/internal/notify"
	"taskservice/internal/testutil"
)

type env struct {
	server *httptest.Server
	pub    *notify.InMemoryPublisher
	fx     *testutil.Fixture
}

func newEnv(t *testing.T) *env {
	t.Helper()
	fx := testutil.NewFixture(t)
	h := httpapi.NewHandler(fx.Svc, fx.Publisher)
	s := httptest.NewServer(httpapi.NewRouter(h))
	t.Cleanup(s.Close)
	return &env{server: s, pub: fx.Publisher, fx: fx}
}

func (e *env) call(t *testing.T, method, path, user string, body any) (int, map[string]any) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.server.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	if user != "" {
		req.Header.Set("X-User-Id", user)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out
}

func futureRFC3339(minutes int) string {
	return time.Now().UTC().Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339)
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func arr(v any) []any {
	a, _ := v.([]any)
	return a
}

func items(v map[string]any) []any { return arr(v["items"]) }

func notifications(e *env) []map[string]any {
	req, err := http.NewRequest("GET", e.server.URL+"/api/dev/notifications", nil)
	if err != nil {
		return []map[string]any{}
	}
	resp, err := e.server.Client().Do(req)
	if err != nil {
		return []map[string]any{}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	out := []map[string]any{}
	for _, it := range items(body) {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func createTask(t *testing.T, e *env, user string, body map[string]any) (int, map[string]any) {
	t.Helper()
	return e.call(t, "POST", "/api/tasks", user, body)
}

// AC-1.1: create returns id, creator auto-participant, endTime optional.
func TestAC1_1_CreateAndAutoParticipant(t *testing.T) {
	e := newEnv(t)
	code, body := createTask(t, e, "alice", map[string]any{
		"title": "t1", "endTime": futureRFC3339(30),
		"participants": []map[string]any{{"userId": "bob"}},
	})
	if code != 201 || str(body["id"]) == "" {
		t.Fatalf("create: code=%d body=%v", code, body)
	}
	ps := arr(body["participants"])
	if len(ps) != 2 {
		t.Fatalf("want 2 participants, got %v", ps)
	}
	first, _ := ps[0].(map[string]any)
	if str(first["userId"]) != "alice" {
		t.Fatalf("creator must be first participant: %v", first)
	}

	// no endTime
	code, _ = createTask(t, e, "alice", map[string]any{"title": "no-end"})
	if code != 201 {
		t.Fatalf("create without endTime: %d", code)
	}
}

// AC-1.2: only creator can update/delete.
func TestAC1_2_OnlyCreatorUpdateDelete(t *testing.T) {
	e := newEnv(t)
	_, body := createTask(t, e, "alice", map[string]any{"title": "t", "endTime": futureRFC3339(30)})
	id := str(body["id"])

	if code, _ := e.call(t, "PUT", "/api/tasks/"+id, "bob", map[string]any{"title": "x"}); code != 403 {
		t.Fatalf("non-creator update: %d", code)
	}
	if code, _ := e.call(t, "DELETE", "/api/tasks/"+id, "bob", nil); code != 403 {
		t.Fatalf("non-creator delete: %d", code)
	}
	if code, b := e.call(t, "PUT", "/api/tasks/"+id, "alice", map[string]any{"title": "updated", "endTime": futureRFC3339(40)}); code != 200 || str(b["title"]) != "updated" {
		t.Fatalf("creator update: %d %v", code, b)
	}
	if code, _ := e.call(t, "DELETE", "/api/tasks/"+id, "alice", nil); code != 204 {
		t.Fatalf("creator delete: %d", code)
	}
}

// AC-1.3: validation table.
func TestAC1_3_Validation400TableDriven(t *testing.T) {
	e := newEnv(t)
	cases := []struct {
		name string
		user string
		body map[string]any
	}{
		{"blank title", "alice", map[string]any{"title": "  "}},
		{"past endTime", "alice", map[string]any{"title": "t", "endTime": "2020-01-01T00:00:00Z"}},
		{"invalid cron", "alice", map[string]any{"title": "t", "cron": "not a cron"}},
		{"minutes too high", "alice", map[string]any{"title": "t", "endTime": futureRFC3339(30), "participants": []map[string]any{{"userId": "bob", "reminders": []int{20161}}}}},
		{"minutes negative", "alice", map[string]any{"title": "t", "endTime": futureRFC3339(30), "participants": []map[string]any{{"userId": "bob", "reminders": []int{-1}}}}},
		{"no endTime with reminder", "alice", map[string]any{"title": "t", "participants": []map[string]any{{"userId": "bob", "reminders": []int{10}}}}},
		{"empty participants", "alice", map[string]any{"title": "t", "participants": []map[string]any{}}},
		{"missing user header", "", map[string]any{"title": "t"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := createTask(t, e, tc.user, tc.body)
			if code != 400 || str(body["code"]) != "E400_VALIDATION" {
				t.Fatalf("want 400 E400_VALIDATION, got %d %v", code, body)
			}
		})
	}
}

// AC-1.4: deletion notifies participants except the operator.
func TestAC1_4_DeleteNotifiesParticipantsExceptOperator(t *testing.T) {
	e := newEnv(t)
	_, body := createTask(t, e, "alice", map[string]any{
		"title": "secret", "endTime": futureRFC3339(30),
		"participants": []map[string]any{{"userId": "bob"}, {"userId": "carol"}},
	})
	id := str(body["id"])
	if code, _ := e.call(t, "DELETE", "/api/tasks/"+id, "alice", nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	msgs := notifications(e)
	if len(msgs) != 2 {
		t.Fatalf("want 2 delete notifications, got %v", msgs)
	}
	for _, m := range msgs {
		if str(m["text"]) != "task secret 已删除" {
			t.Fatalf("wrong text: %v", m)
		}
		if str(m["toUserId"]) == "alice" {
			t.Fatalf("operator must not receive delete notice: %v", m)
		}
	}
}

// AC-2.1 / AC-2.4: completion text, self-completion, normal task leaves pending.
func TestAC2_1_CompletionTextExactAndSelfCompletion(t *testing.T) {
	e := newEnv(t)
	_, body := createTask(t, e, "alice", map[string]any{
		"title": "review", "endTime": futureRFC3339(30),
		"participants": []map[string]any{{"userId": "bob"}},
	})
	id := str(body["id"])
	if code, _ := e.call(t, "POST", "/api/tasks/"+id+"/completion", "bob", map[string]any{}); code != 200 {
		t.Fatalf("complete: %d", code)
	}
	msgs := notifications(e)
	found := false
	for _, m := range msgs {
		if str(m["text"]) == "bob 完成了 task review" && str(m["toUserId"]) == "alice" {
			found = true
		}
	}
	if !found {
		t.Fatalf("completion notice missing: %v", msgs)
	}
	_, pending := e.call(t, "GET", "/api/users/bob/tasks?status=pending", "", nil)
	if len(items(pending)) != 0 {
		t.Fatalf("completed normal task must leave pending: %v", pending)
	}
	_, completed := e.call(t, "GET", "/api/users/bob/tasks?status=completed", "", nil)
	if len(items(completed)) != 1 {
		t.Fatalf("completed list must have 1: %v", completed)
	}

	// self completion by creator still notifies creator
	_, body2 := createTask(t, e, "alice", map[string]any{"title": "self", "endTime": futureRFC3339(30)})
	id2 := str(body2["id"])
	e.call(t, "POST", "/api/tasks/"+id2+"/completion", "alice", map[string]any{})
	selfFound := false
	for _, m := range notifications(e) {
		if str(m["text"]) == "alice 完成了 task self" && str(m["toUserId"]) == "alice" {
			selfFound = true
		}
	}
	if !selfFound {
		t.Fatalf("self completion must notify creator")
	}
}

// AC-2.2: non-participant 403, re-complete 409, missing 404.
func TestAC2_2_ForbiddenConflictNotFound(t *testing.T) {
	e := newEnv(t)
	_, body := createTask(t, e, "alice", map[string]any{"title": "t", "endTime": futureRFC3339(30)})
	id := str(body["id"])
	if code, _ := e.call(t, "POST", "/api/tasks/"+id+"/completion", "stranger", map[string]any{}); code != 403 {
		t.Fatalf("non-participant: %d", code)
	}
	e.call(t, "POST", "/api/tasks/"+id+"/completion", "alice", map[string]any{})
	if code, b := e.call(t, "POST", "/api/tasks/"+id+"/completion", "alice", map[string]any{}); code != 409 || str(b["code"]) != "E409_CONFLICT" {
		t.Fatalf("re-complete: %d %v", code, b)
	}
	if code, b := e.call(t, "POST", "/api/tasks/99999/completion", "alice", map[string]any{}); code != 404 || str(b["code"]) != "E404_NOT_FOUND" {
		t.Fatalf("missing task: %d %v", code, b)
	}
}

// AC-2.3 / AC-3.1 / AC-3.2: recurring keeps 1 pending, advances end time, appends completed.
func TestAC2_3_RecurringAdvancesAndStaysPending(t *testing.T) {
	e := newEnv(t)
	expr := "0 9 * * MON-FRI"
	_, body := createTask(t, e, "alice", map[string]any{
		"title": "standup", "cron": expr,
		"participants": []map[string]any{{"userId": "bob"}},
	})
	id := str(body["id"])
	firstEnd := str(body["endTime"])
	if firstEnd == "" {
		t.Fatalf("recurring task must get first endTime at creation: %v", body)
	}
	expected, err := cron.Next(expr, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if firstEnd != expected.Format(time.RFC3339Nano) {
		t.Fatalf("first endTime %s != %s", firstEnd, expected.Format(time.RFC3339Nano))
	}
	code, done := e.call(t, "POST", "/api/tasks/"+id+"/completion", "bob", map[string]any{})
	if code != 200 {
		t.Fatalf("complete: %d", code)
	}
	nextEnd := str(done["nextEndTime"])
	if nextEnd == "" || nextEnd == firstEnd {
		t.Fatalf("recurring completion must advance to the next period: %v", done)
	}
	_, pending := e.call(t, "GET", "/api/users/alice/tasks?status=pending", "", nil)
	if len(items(pending)) != 1 {
		t.Fatalf("recurring task must stay 1 in pending: %v", pending)
	}
	pend0, _ := items(pending)[0].(map[string]any)
	if str(pend0["endTime"]) != nextEnd {
		t.Fatalf("pending endTime %q must equal cron.next(completion) %q", str(pend0["endTime"]), nextEnd)
	}
	_, completed := e.call(t, "GET", "/api/users/bob/tasks?status=completed", "", nil)
	if len(items(completed)) != 1 {
		t.Fatalf("each completion adds one record: %v", completed)
	}
}

// AC-3.1: pending ordering — with endTime first ordered by endTime, then without.
func TestAC3_1_PendingOrdering(t *testing.T) {
	e := newEnv(t)
	createTask(t, e, "alice", map[string]any{"title": "late", "endTime": futureRFC3339(60)})
	createTask(t, e, "alice", map[string]any{"title": "early", "endTime": futureRFC3339(10)})
	createTask(t, e, "alice", map[string]any{"title": "no-end"})
	_, body := e.call(t, "GET", "/api/users/alice/tasks?status=pending", "", nil)
	it := items(body)
	if len(it) != 3 {
		t.Fatalf("want 3: %v", body)
	}
	titles := []string{}
	for _, x := range it {
		m, _ := x.(map[string]any)
		titles = append(titles, str(m["title"]))
	}
	if titles[0] != "early" || titles[1] != "late" || titles[2] != "no-end" {
		t.Fatalf("bad order: %v", titles)
	}
}

// AC-3.2 + AC-3.3: completed ordering, total, participant snapshot, no user header needed.
func TestAC3_2_CompletedOrderingTotalAndSnapshot(t *testing.T) {
	e := newEnv(t)
	_, b1 := createTask(t, e, "alice", map[string]any{"title": "first", "endTime": futureRFC3339(30), "participants": []map[string]any{{"userId": "bob"}}})
	_, b2 := createTask(t, e, "alice", map[string]any{"title": "second", "endTime": futureRFC3339(30), "participants": []map[string]any{{"userId": "bob"}}})
	e.call(t, "POST", "/api/tasks/"+str(b1["id"])+"/completion", "bob", map[string]any{})
	time.Sleep(2 * time.Millisecond)
	e.call(t, "POST", "/api/tasks/"+str(b2["id"])+"/completion", "bob", map[string]any{})

	_, body := e.call(t, "GET", "/api/users/bob/tasks?status=completed&limit=1&offset=0", "", nil)
	if int(body["total"].(float64)) != 2 || len(items(body)) != 1 {
		t.Fatalf("paging: %v", body)
	}
	one, _ := items(body)[0].(map[string]any)
	if str(one["taskTitle"]) != "first" {
		t.Fatalf("completed must sort by completedAt asc: %v", one)
	}

	// edit removes bob from participants, but history snapshot keeps his record
	e.call(t, "PUT", "/api/tasks/"+str(b1["id"]), "alice", map[string]any{"title": "first", "endTime": futureRFC3339(30), "participants": []map[string]any{{"userId": "carol"}}})
	_, body = e.call(t, "GET", "/api/users/bob/tasks?status=completed", "", nil)
	if int(body["total"].(float64)) != 2 {
		t.Fatalf("participant snapshot must survive edit: %v", body)
	}

	// D-13: limit is capped at 200 and a negative offset falls back to 0.
	_, capped := e.call(t, "GET", "/api/users/bob/tasks?status=completed&limit=1000&offset=-5", "", nil)
	if int(capped["limit"].(float64)) != 200 || int(capped["offset"].(float64)) != 0 {
		t.Fatalf("pagination must clamp limit=200 and offset=0: %v", capped)
	}
}

// AC-4.1 / AC-4.2 / AC-4.3: reminders fire at threshold, dedup, 14 days, no endTime never.
func TestAC4_1_4_2_4_3_Reminders(t *testing.T) {
	e := newEnv(t)
	// 15 days out, so both the 14-day and the 10-minute thresholds are in the future.
	end := time.Now().UTC().Add(15 * 24 * time.Hour)
	_, body := createTask(t, e, "alice", map[string]any{
		"title": "deadline", "endTime": end.Format(time.RFC3339),
		"participants": []map[string]any{
			{"userId": "bob", "reminders": []int{10}},
			{"userId": "carol", "reminders": []int{20160}},
		},
	})
	_ = body
	// AC-4.1: the earliest threshold (14 days before) fires first.
	at14 := end.Add(-20160 * time.Minute).Add(time.Second)
	e.call(t, "POST", "/api/dev/reminders/tick", "", map[string]any{"now": at14.Format(time.RFC3339)})
	msgs := notifications(e)
	if len(msgs) != 1 || str(msgs[0]["text"]) != "task deadline 即将结束" || str(msgs[0]["toUserId"]) != "carol" {
		t.Fatalf("only carol's 14-day reminder should fire: %v", msgs)
	}
	// AC-4.1: bob's 10-minute threshold fires later.
	at10 := end.Add(-10 * time.Minute).Add(time.Second)
	e.call(t, "POST", "/api/dev/reminders/tick", "", map[string]any{"now": at10.Format(time.RFC3339)})
	msgs = notifications(e)
	if len(msgs) != 2 || str(msgs[1]["toUserId"]) != "bob" {
		t.Fatalf("bob's 10-min reminder must fire: %v", msgs)
	}
	// AC-4.2: re-ticking either instant must not publish again.
	e.call(t, "POST", "/api/dev/reminders/tick", "", map[string]any{"now": at10.Format(time.RFC3339)})
	e.call(t, "POST", "/api/dev/reminders/tick", "", map[string]any{"now": at14.Format(time.RFC3339)})
	if got := len(notifications(e)); got != 2 {
		t.Fatalf("same key must fire once, got %d", got)
	}
	// AC-4.3: no-endTime tasks can never carry a reminder (creation is rejected by AC-1.3).
	code, invalid := createTask(t, e, "alice", map[string]any{"title": "forever", "participants": []map[string]any{{"userId": "bob", "reminders": []int{0}}}})
	if code != 400 || str(invalid["code"]) != "E400_VALIDATION" {
		t.Fatalf("no-endTime with reminder must be rejected: %d %v", code, invalid)
	}
	before := len(notifications(e))
	e.call(t, "POST", "/api/dev/reminders/tick", "", map[string]any{"now": time.Now().UTC().Format(time.RFC3339)})
	if got := len(notifications(e)); got != before {
		t.Fatalf("no endTime task should not fire reminders")
	}
}

// AC-4.2: completing a task stops reminders; new recurring period can re-fire.
func TestAC4_2_NoFireAfterCompleteAndNewPeriodRefire(t *testing.T) {
	e := newEnv(t)
	end := time.Now().UTC().Add(time.Hour)
	_, body := createTask(t, e, "alice", map[string]any{
		"title": "cycle", "endTime": end.Format(time.RFC3339),
		"participants": []map[string]any{{"userId": "bob", "reminders": []int{10}}},
	})
	id := str(body["id"])
	at := end.Add(-10 * time.Minute).Add(time.Second)
	e.call(t, "POST", "/api/dev/reminders/tick", "", map[string]any{"now": at.Format(time.RFC3339)})
	before := len(notifications(e))
	if before != 1 {
		t.Fatalf("first reminder: %v", notifications(e))
	}
	e.call(t, "POST", "/api/tasks/"+id+"/completion", "bob", map[string]any{})
	e.call(t, "POST", "/api/dev/reminders/tick", "", map[string]any{"now": at.Format(time.RFC3339)})
	if got := len(notifications(e)); got != before+1 {
		t.Fatalf("completed task must not fire reminders: %v", notifications(e))
	}
}

// AC-4.2: a recurring task may fire the same user's reminder again in a new period.
func TestAC4_2_RecurringNewPeriodRefires(t *testing.T) {
	e := newEnv(t)
	expr := "0 9 * * MON-FRI"
	_, body := createTask(t, e, "alice", map[string]any{
		"title": "cycle", "cron": expr,
		"participants": []map[string]any{{"userId": "bob", "reminders": []int{10}}},
	})
	id, firstEnd := str(body["id"]), str(body["endTime"])
	if firstEnd == "" {
		t.Fatalf("recurring task needs first period end: %v", body)
	}
	firstEndTime, err := time.Parse(time.RFC3339Nano, firstEnd)
	if err != nil {
		t.Fatal(err)
	}
	tick := func(at time.Time) {
		e.call(t, "POST", "/api/dev/reminders/tick", "", map[string]any{"now": at.Format(time.RFC3339)})
	}
	tick(firstEndTime.Add(-10 * time.Minute).Add(time.Second))
	if got := len(notifications(e)); got != 1 {
		t.Fatalf("first period reminder: %v", notifications(e))
	}
	code, done := e.call(t, "POST", "/api/tasks/"+id+"/completion", "bob", map[string]any{})
	if code != 200 {
		t.Fatalf("complete: %d", code)
	}
	secondEnd := str(done["nextEndTime"])
	if secondEnd == "" || secondEnd == firstEnd {
		t.Fatalf("must advance period: %v", done)
	}
	secondEndTime, err := time.Parse(time.RFC3339Nano, secondEnd)
	if err != nil {
		t.Fatal(err)
	}
	tick(secondEndTime.Add(-10 * time.Minute).Add(time.Second))
	remindersToBob := 0
	for _, m := range notifications(e) {
		if str(m["toUserId"]) == "bob" && str(m["text"]) == "task cycle 即将结束" {
			remindersToBob++
		}
	}
	if remindersToBob != 2 {
		t.Fatalf("new period must be able to re-fire (2 reminders to bob): %v", notifications(e))
	}
}

// AC-5.1 / AC-5.2: exact texts and queryable publisher.
func TestAC5_1_5_2_TextsAndQueryable(t *testing.T) {
	if got := notify.Completed("u", "t"); got != "u 完成了 task t" {
		t.Fatalf("completed text: %q", got)
	}
	if got := notify.Deleted("t"); got != "task t 已删除" {
		t.Fatalf("deleted text: %q", got)
	}
	if got := notify.Reminder("t"); got != "task t 即将结束" {
		t.Fatalf("reminder text: %q", got)
	}
	e := newEnv(t)
	_, body := createTask(t, e, "alice", map[string]any{"title": "x", "endTime": futureRFC3339(30)})
	e.call(t, "POST", "/api/tasks/"+str(body["id"])+"/completion", "alice", map[string]any{})
	code, list := e.call(t, "GET", "/api/dev/notifications", "", nil)
	if code != 200 || len(items(list)) != 1 {
		t.Fatalf("dev notifications query: %d %v", code, list)
	}
}

func TestCronNextMonFriUTC(t *testing.T) {
	friday := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC) // Friday
	next, err := cron.Next("0 9 * * MON-FRI", friday)
	if err != nil {
		t.Fatal(err)
	}
	if next.Weekday() != time.Monday || next.Hour() != 9 {
		t.Fatalf("next after Friday 9:00 should be Monday 9:00 UTC, got %s", next)
	}
	_ = context.Background()
	_ = fmt.Sprintf
	_ = strings.TrimSpace
}
