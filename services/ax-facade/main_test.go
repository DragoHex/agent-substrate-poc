package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type stubRunner struct {
	out string
	err error
}

func (s stubRunner) Run(_ context.Context, _ string, req RunRequest) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return s.out + ":" + req.Agent, nil
}

func TestHealthz(t *testing.T) {
	srv := NewServer("secret-token", stubRunner{}, time.Second)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestAuthRejected(t *testing.T) {
	srv := NewServer("secret-token", stubRunner{}, time.Second)
	body := bytes.NewBufferString(`{"agent":"researcher","topic":"t","prompt":"p"}`)
	req := httptest.NewRequest(http.MethodPost, "/runs", body)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	req2 := httptest.NewRequest(http.MethodPost, "/runs", bytes.NewBufferString(`{}`))
	req2.Header.Set("Authorization", "Bearer wrong")
	rec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", rec2.Code)
	}
}

func TestValidationRejected(t *testing.T) {
	srv := NewServer("secret-token", stubRunner{}, time.Second)
	for _, payload := range []string{
		`{"agent":"unknown","topic":"t","prompt":"p"}`,
		`{"agent":"researcher","topic":"","prompt":"p"}`,
		`{"agent":"researcher","topic":"t","prompt":""}`,
		`{"agent":"writer"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/runs", bytes.NewBufferString(payload))
		req.Header.Set("Authorization", "Bearer secret-token")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("payload %s: expected 400, got %d", payload, rec.Code)
		}
	}
}

func TestAsyncRunLifecycle(t *testing.T) {
	srv := NewServer("secret-token", stubRunner{out: "ok-md"}, time.Second)
	h := srv.Handler()

	req := httptest.NewRequest(http.MethodPost, "/runs", bytes.NewBufferString(`{"agent":"pipeline","topic":"K8s","prompt":"Explain"}`))
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}

	var accepted struct {
		RunID string `json:"run_id"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&accepted); err != nil {
		t.Fatalf("decode 202: %v", err)
	}

	var got RunRecord
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		getReq := httptest.NewRequest(http.MethodGet, "/runs/"+accepted.RunID, nil)
		getReq.Header.Set("Authorization", "Bearer secret-token")
		getRec := httptest.NewRecorder()
		h.ServeHTTP(getRec, getReq)
		if getRec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", getRec.Code)
		}
		_ = json.NewDecoder(getRec.Body).Decode(&got)
		if got.Status == StatusSucceeded {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got.Status != StatusSucceeded || got.Output != "ok-md:pipeline" {
		t.Fatalf("unexpected final run record: %+v", got)
	}
}

func TestFailedRunAndNotFound(t *testing.T) {
	srv := NewServer("secret-token", stubRunner{err: errors.New("boom")}, time.Second)
	h := srv.Handler()

	req404 := httptest.NewRequest(http.MethodGet, "/runs/does-not-exist", nil)
	req404.Header.Set("Authorization", "Bearer secret-token")
	rec404 := httptest.NewRecorder()
	h.ServeHTTP(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec404.Code)
	}

	req := httptest.NewRequest(http.MethodPost, "/runs", bytes.NewBufferString(`{"agent":"writer","topic":"t","dry_run":true}`))
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var accepted struct {
		RunID string `json:"run_id"`
	}
	_ = json.NewDecoder(rec.Body).Decode(&accepted)

	var got RunRecord
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		getReq := httptest.NewRequest(http.MethodGet, "/runs/"+accepted.RunID, nil)
		getReq.Header.Set("Authorization", "Bearer secret-token")
		getRec := httptest.NewRecorder()
		h.ServeHTTP(getRec, getReq)
		_ = json.NewDecoder(getRec.Body).Decode(&got)
		if got.Status == StatusFailed {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got.Status != StatusFailed || got.Error != "boom" {
		t.Fatalf("unexpected failed record: %+v", got)
	}
}

func TestRunEventsSSE(t *testing.T) {
	srv := NewServer("secret-token", stubRunner{out: "ok-md"}, time.Second)
	h := srv.Handler()

	// Negative: unauthenticated
	unauthRec := httptest.NewRecorder()
	h.ServeHTTP(unauthRec, httptest.NewRequest(http.MethodGet, "/runs/abc/events", nil))
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", unauthRec.Code)
	}

	// Negative: unknown run_id
	missingReq := httptest.NewRequest(http.MethodGet, "/runs/missing-id/events?token=secret-token", nil)
	missingRec := httptest.NewRecorder()
	h.ServeHTTP(missingRec, missingReq)
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown run, got %d", missingRec.Code)
	}

	// Positive + Edge (late replay after run finishes): create run, wait for completion, then connect via ?token=
	postReq := httptest.NewRequest(http.MethodPost, "/runs", bytes.NewBufferString(`{"agent":"writer","topic":"t","dry_run":true}`))
	postReq.Header.Set("Authorization", "Bearer secret-token")
	postRec := httptest.NewRecorder()
	h.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", postRec.Code)
	}
	var accepted struct {
		RunID string `json:"run_id"`
	}
	_ = json.NewDecoder(postRec.Body).Decode(&accepted)

	// Wait until terminal so we also verify late-join replay closes cleanly.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		getReq := httptest.NewRequest(http.MethodGet, "/runs/"+accepted.RunID, nil)
		getReq.Header.Set("Authorization", "Bearer secret-token")
		getRec := httptest.NewRecorder()
		h.ServeHTTP(getRec, getReq)
		var r RunRecord
		_ = json.NewDecoder(getRec.Body).Decode(&r)
		if r.Status == StatusSucceeded {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	sseReq := httptest.NewRequest(http.MethodGet, "/runs/"+accepted.RunID+"/events?token=secret-token", nil)
	sseRec := httptest.NewRecorder()
	h.ServeHTTP(sseRec, sseReq)
	if sseRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for SSE, got %d", sseRec.Code)
	}
	if ct := sseRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}

	var events []RunEvent
	sc := bufio.NewScanner(sseRec.Body)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "data: ") {
			var ev RunEvent
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
				t.Fatalf("decode SSE event %q: %v", line, err)
			}
			events = append(events, ev)
		}
	}
	if len(events) < 2 {
		t.Fatalf("expected at least 2 replayed SSE events, got %d", len(events))
	}
	for i, ev := range events {
		if ev.Seq != i+1 {
			t.Fatalf("expected sequential seq %d, got %d", i+1, ev.Seq)
		}
		if ev.Component == "" || ev.UIState == "" || ev.Timestamp.IsZero() {
			t.Fatalf("event missing required fields: %+v", ev)
		}
	}
	last := events[len(events)-1]
	if last.UIState != "Done" {
		t.Fatalf("expected terminal UIState Done, got %q", last.UIState)
	}
}

func TestArtifactsAPI(t *testing.T) {
	srv := NewServer("secret-token", stubRunner{out: "# Report\n\nhello"}, time.Second)
	h := srv.Handler()

	// Negative: unauthenticated
	unauth := httptest.NewRecorder()
	h.ServeHTTP(unauth, httptest.NewRequest(http.MethodGet, "/artifacts", nil))
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauth.Code)
	}

	// Edge: empty list returns JSON [] (not null)
	emptyReq := httptest.NewRequest(http.MethodGet, "/artifacts", nil)
	emptyReq.Header.Set("Authorization", "Bearer secret-token")
	emptyRec := httptest.NewRecorder()
	h.ServeHTTP(emptyRec, emptyReq)
	if emptyRec.Code != http.StatusOK || strings.TrimSpace(emptyRec.Body.String()) != "[]" {
		t.Fatalf("expected 200 [], got %d %s", emptyRec.Code, emptyRec.Body.String())
	}

	// Negative: invalid key (path traversal) -> 400, missing key -> 404
	badReq := httptest.NewRequest(http.MethodGet, "/artifacts/..%2Fetc%2Fpasswd", nil)
	badReq.Header.Set("Authorization", "Bearer secret-token")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid key, got %d", badRec.Code)
	}

	missReq := httptest.NewRequest(http.MethodGet, "/artifacts/nonexistent.md", nil)
	missReq.Header.Set("Authorization", "Bearer secret-token")
	missRec := httptest.NewRecorder()
	h.ServeHTTP(missRec, missReq)
	if missRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing key, got %d", missRec.Code)
	}

	// Positive: run saves artifact and GET /artifacts + GET /artifacts/{key} return it
	postReq := httptest.NewRequest(http.MethodPost, "/runs", bytes.NewBufferString(`{"agent":"writer","topic":"Zero Secret","dry_run":true}`))
	postReq.Header.Set("Authorization", "Bearer secret-token")
	postRec := httptest.NewRecorder()
	h.ServeHTTP(postRec, postReq)
	var accepted struct {
		RunID string `json:"run_id"`
	}
	_ = json.NewDecoder(postRec.Body).Decode(&accepted)

	var rec RunRecord
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		getReq := httptest.NewRequest(http.MethodGet, "/runs/"+accepted.RunID, nil)
		getReq.Header.Set("Authorization", "Bearer secret-token")
		getRec := httptest.NewRecorder()
		h.ServeHTTP(getRec, getReq)
		_ = json.NewDecoder(getRec.Body).Decode(&rec)
		if rec.Status == StatusSucceeded {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if rec.ArtifactKey == "" {
		t.Fatalf("expected non-empty artifact_key on succeeded RunRecord: %+v", rec)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/artifacts", nil)
	listReq.Header.Set("Authorization", "Bearer secret-token")
	listRec := httptest.NewRecorder()
	h.ServeHTTP(listRec, listReq)
	var items []ArtifactMeta
	if err := json.NewDecoder(listRec.Body).Decode(&items); err != nil {
		t.Fatalf("decode artifacts list: %v", err)
	}
	if len(items) != 1 || items[0].Key != rec.ArtifactKey {
		t.Fatalf("unexpected artifacts list: %+v", items)
	}

	fetchReq := httptest.NewRequest(http.MethodGet, "/artifacts/"+rec.ArtifactKey, nil)
	fetchReq.Header.Set("Authorization", "Bearer secret-token")
	fetchRec := httptest.NewRecorder()
	h.ServeHTTP(fetchRec, fetchReq)
	if fetchRec.Code != http.StatusOK || fetchRec.Body.String() != "# Report\n\nhello:writer" {
		t.Fatalf("unexpected artifact body %d: %q", fetchRec.Code, fetchRec.Body.String())
	}

	// Negative: delete invalid / nonexistent artifact
	delBad := httptest.NewRequest(http.MethodDelete, "/artifacts/..%2Fetc%2Fpasswd", nil)
	delBad.Header.Set("Authorization", "Bearer secret-token")
	delBadRec := httptest.NewRecorder()
	h.ServeHTTP(delBadRec, delBad)
	if delBadRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid delete key, got %d", delBadRec.Code)
	}

	delMiss := httptest.NewRequest(http.MethodDelete, "/artifacts/nonexistent.md", nil)
	delMiss.Header.Set("Authorization", "Bearer secret-token")
	delMissRec := httptest.NewRecorder()
	h.ServeHTTP(delMissRec, delMiss)
	if delMissRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on missing delete key, got %d", delMissRec.Code)
	}

	// Positive: delete existing artifact and verify it is gone
	delReq := httptest.NewRequest(http.MethodDelete, "/artifacts/"+rec.ArtifactKey, nil)
	delReq.Header.Set("Authorization", "Bearer secret-token")
	delRec := httptest.NewRecorder()
	h.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on delete, got %d: %s", delRec.Code, delRec.Body.String())
	}

	getAfterDel := httptest.NewRequest(http.MethodGet, "/artifacts/"+rec.ArtifactKey, nil)
	getAfterDel.Header.Set("Authorization", "Bearer secret-token")
	getAfterDelRec := httptest.NewRecorder()
	h.ServeHTTP(getAfterDelRec, getAfterDel)
	if getAfterDelRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", getAfterDelRec.Code)
	}
}

type stubTaskController struct {
	suspended []string
	resumed   []string
	err       error
}

func (s *stubTaskController) SuspendTask(_ context.Context, name string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	s.suspended = append(s.suspended, name)
	return "TASK_STATE_SUSPENDED", nil
}

func (s *stubTaskController) ResumeTask(_ context.Context, name string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	s.resumed = append(s.resumed, name)
	return "TASK_STATE_RESUMING", nil
}

func TestTaskSuspendResume(t *testing.T) {
	ctrl := &stubTaskController{}
	srv := NewServer("secret-token", stubRunner{out: "ok"}, time.Second)
	srv.tasks = ctrl
	h := srv.Handler()

	// Negative: unauthenticated
	unauth := httptest.NewRecorder()
	h.ServeHTTP(unauth, httptest.NewRequest(http.MethodPost, "/tasks/run-1-wri/suspend", nil))
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauth.Code)
	}

	// Negative: invalid task name
	badReq := httptest.NewRequest(http.MethodPost, "/tasks/..%2Fbad/suspend", nil)
	badReq.Header.Set("Authorization", "Bearer secret-token")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid task name, got %d", badRec.Code)
	}

	// Positive: suspend then resume
	susReq := httptest.NewRequest(http.MethodPost, "/tasks/run-1-wri/suspend", nil)
	susReq.Header.Set("Authorization", "Bearer secret-token")
	susRec := httptest.NewRecorder()
	h.ServeHTTP(susRec, susReq)
	if susRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on suspend, got %d: %s", susRec.Code, susRec.Body.String())
	}
	var susBody map[string]string
	_ = json.NewDecoder(susRec.Body).Decode(&susBody)
	if susBody["ax_state"] != "TASK_STATE_SUSPENDED" || susBody["ui_state"] != "Suspended" {
		t.Fatalf("unexpected suspend response: %+v", susBody)
	}

	resReq := httptest.NewRequest(http.MethodPost, "/tasks/run-1-wri/resume", nil)
	resReq.Header.Set("Authorization", "Bearer secret-token")
	resRec := httptest.NewRecorder()
	h.ServeHTTP(resRec, resReq)
	if resRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on resume, got %d: %s", resRec.Code, resRec.Body.String())
	}
	var resBody map[string]string
	_ = json.NewDecoder(resRec.Body).Decode(&resBody)
	if resBody["ax_state"] != "TASK_STATE_RESUMING" || resBody["ui_state"] != "Resumed" {
		t.Fatalf("unexpected resume response: %+v", resBody)
	}
	if len(ctrl.suspended) != 1 || len(ctrl.resumed) != 1 {
		t.Fatalf("expected controller calls, got suspended=%v resumed=%v", ctrl.suspended, ctrl.resumed)
	}

	// Negative: backend failure -> 502
	ctrl.err = errors.New("ax-server unreachable")
	errReq := httptest.NewRequest(http.MethodPost, "/tasks/run-1-wri/suspend", nil)
	errReq.Header.Set("Authorization", "Bearer secret-token")
	errRec := httptest.NewRecorder()
	h.ServeHTTP(errRec, errReq)
	if errRec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 on backend failure, got %d", errRec.Code)
	}
}

func TestTaskNameReuseValidationAndRecord(t *testing.T) {
	srv := NewServer("secret-token", stubRunner{out: "reused-md"}, time.Second)
	h := srv.Handler()

	// Negative: invalid task_name -> 400
	badReq := httptest.NewRequest(http.MethodPost, "/runs", bytes.NewBufferString(`{"agent":"writer","topic":"t","task_name":"../bad"}`))
	badReq.Header.Set("Authorization", "Bearer secret-token")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid task_name, got %d", badRec.Code)
	}

	// Negative: invalid provider -> 400
	badProvReq := httptest.NewRequest(http.MethodPost, "/runs", bytes.NewBufferString(`{"agent":"writer","topic":"t","provider":"unknown-llm"}`))
	badProvReq.Header.Set("Authorization", "Bearer secret-token")
	badProvRec := httptest.NewRecorder()
	h.ServeHTTP(badProvRec, badProvReq)
	if badProvRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid provider, got %d", badProvRec.Code)
	}

	// Positive: valid task_name + google provider is accepted and preserved on RunRecord
	req := httptest.NewRequest(http.MethodPost, "/runs", bytes.NewBufferString(`{"agent":"writer","topic":"t","provider":"google","dry_run":true,"keep_warm":true,"task_name":"run-warm123-wri"}`))
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	var accepted struct {
		RunID string `json:"run_id"`
	}
	_ = json.NewDecoder(rec.Body).Decode(&accepted)

	getReq := httptest.NewRequest(http.MethodGet, "/runs/"+accepted.RunID, nil)
	getReq.Header.Set("Authorization", "Bearer secret-token")
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, getReq)
	var got RunRecord
	_ = json.NewDecoder(getRec.Body).Decode(&got)
	if got.TaskName != "run-warm123-wri" {
		t.Fatalf("expected reused task_name run-warm123-wri, got %q", got.TaskName)
	}
}

func collectEvents(t *testing.T, hub *eventHub, runID string) []RunEvent {
	t.Helper()
	backlog, _, _, _ := hub.subscribe(runID)
	return backlog
}

func TestExecuteRunEmitsRunStateCompleted(t *testing.T) {
	srv := NewServer("secret-token", stubRunner{out: "ok-md"}, time.Second)
	h := srv.Handler()

	postReq := httptest.NewRequest(http.MethodPost, "/runs", bytes.NewBufferString(`{"agent":"writer","topic":"t","dry_run":true,"keep_warm":true}`))
	postReq.Header.Set("Authorization", "Bearer secret-token")
	postRec := httptest.NewRecorder()
	h.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", postRec.Code)
	}
	var accepted struct {
		RunID string `json:"run_id"`
	}
	_ = json.NewDecoder(postRec.Body).Decode(&accepted)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		getReq := httptest.NewRequest(http.MethodGet, "/runs/"+accepted.RunID, nil)
		getReq.Header.Set("Authorization", "Bearer secret-token")
		getRec := httptest.NewRecorder()
		h.ServeHTTP(getRec, getReq)
		var r RunRecord
		_ = json.NewDecoder(getRec.Body).Decode(&r)
		if r.Status == StatusSucceeded {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	events := collectEvents(t, srv.hub, accepted.RunID)
	last := events[len(events)-1]
	if last.AXState != "RUN_STATE_COMPLETED" || last.UIState != "Done" || last.Component != "ax-ui" || last.Source != "ax-facade" || last.Target != "ax-ui" {
		t.Fatalf("expected terminal RUN_STATE_COMPLETED/Done on ax-facade->ax-ui, got %+v", last)
	}
}

func TestAXRunnerIngressEgressOrdering(t *testing.T) {
	hub := newEventHub()
	r := newAXRunner(Config{}, hub, nil)
	runID := "ord1"

	r.emitIngress(runID, "run-ord1-wri", "mTLS :443 seed + exec -> run-ord1-wri", "writer")
	// Dry-run should emit no egress/llm events.
	r.emitEgressAndLLM(runID, "run-ord1-wri", "google", "writer-gw", true)
	evs := collectEvents(t, hub, runID)
	if len(evs) != 4 {
		t.Fatalf("expected 4 ingress events (plus executing) in dry-run, got %d", len(evs))
	}
	if evs[0].Source != "ax-facade" || evs[0].Target != "atenet-router" {
		t.Fatalf("expected ax-facade->atenet-router at index 0, got %+v", evs[0])
	}
	if evs[1].Source != "ate-idp-server" || evs[1].Target != "atenet-router" {
		t.Fatalf("expected ate-idp-server->atenet-router at index 1, got %+v", evs[1])
	}
	if evs[2].Source != "atenet-router" || evs[2].Target != "ax-pool" {
		t.Fatalf("expected atenet-router->ax-pool at index 2, got %+v", evs[2])
	}
	if evs[3].Component != "ax-pool" || !strings.Contains(evs[3].Detail, "Executing writer in gVisor") {
		t.Fatalf("expected 4th event to be Executing writer in gVisor, got %+v", evs[3])
	}

	// Non-dry-run emits atenet-egress -> llm -> atenet-egress -> ax-pool, then guest output return via atenet-router.
	r.emitEgressAndLLM(runID, "run-ord1-wri", "google", "writer-gw", false)
	r.emitGuestOutputReturn(runID, "run-ord1-wri")
	evs = collectEvents(t, hub, runID)
	if len(evs) != 10 {
		t.Fatalf("expected 10 events after egress/llm + return, got %d", len(evs))
	}
	if evs[4].Source != "ax-pool" || evs[4].Target != "atenet-egress" {
		t.Fatalf("expected ax-pool->atenet-egress at index 4, got %+v", evs[4])
	}
	if evs[5].Source != "atenet-egress" || evs[5].Target != "llm" {
		t.Fatalf("expected atenet-egress->llm at index 5, got %+v", evs[5])
	}
	if evs[6].Source != "llm" || evs[6].Target != "atenet-egress" {
		t.Fatalf("expected llm->atenet-egress at index 6, got %+v", evs[6])
	}
	if evs[7].Source != "atenet-egress" || evs[7].Target != "ax-pool" {
		t.Fatalf("expected atenet-egress->ax-pool at index 7, got %+v", evs[7])
	}
	if evs[8].Source != "ax-pool" || evs[8].Target != "atenet-router" {
		t.Fatalf("expected ax-pool->atenet-router at index 8, got %+v", evs[8])
	}
	if evs[9].Source != "atenet-router" || evs[9].Target != "ax-facade" {
		t.Fatalf("expected atenet-router->ax-facade at index 9, got %+v", evs[9])
	}
}

func TestAXRunnerSnapshotAndDeleteEvents(t *testing.T) {
	hub := newEventHub()
	r := newAXRunner(Config{}, hub, nil)
	runID := "snap1"
	taskName := "run-snap1-wri"

	r.emitSnapshotRestore(runID, taskName)
	r.emitSnapshotCheckpoint(runID, taskName)
	r.emitTaskDeleted(runID, taskName)

	evs := collectEvents(t, hub, runID)
	if len(evs) != 3 {
		t.Fatalf("expected 3 lifecycle events, got %d", len(evs))
	}
	if evs[0].Source != "rustfs" || evs[0].Target != "ate-api-server" || evs[0].AXState != "TASK_STATE_RESUMING" {
		t.Fatalf("unexpected restore event: %+v", evs[0])
	}
	if evs[1].Source != "ate-api-server" || evs[1].Target != "rustfs" || evs[1].AXState != "TASK_STATE_SUSPENDING" {
		t.Fatalf("unexpected checkpoint event: %+v", evs[1])
	}
	if evs[2].Source != "ax-server" || evs[2].Target != "ax-pool" || evs[2].AXState != "TASK_STATE_DELETING" || evs[2].UIState != "Done" {
		t.Fatalf("unexpected delete event: %+v", evs[2])
	}
}

func TestPipelineIntermediateArtifactHandoff(t *testing.T) {
	hub := newEventHub()
	store := newMemoryArtifactStore()
	r := newAXRunner(Config{}, hub, store)
	runID := "pipe1"

	r.handoffResearchToWriter(context.Background(), runID, "gVisor", "# Research\n\nFindings")

	_, data, err := store.Get(context.Background(), "pipe1-research.md")
	if err != nil {
		t.Fatalf("expected intermediate research artifact saved: %v", err)
	}
	if string(data) != "# Research\n\nFindings" {
		t.Fatalf("unexpected intermediate research content: %q", string(data))
	}

	evs := collectEvents(t, hub, runID)
	if len(evs) != 2 {
		t.Fatalf("expected 2 handoff events (save + read), got %d", len(evs))
	}
	if evs[0].Source != "ax-facade" || evs[0].Target != "rustfs" {
		t.Fatalf("expected ax-facade->rustfs save event, got %+v", evs[0])
	}
	if evs[1].Source != "rustfs" || evs[1].Target != "ax-facade" {
		t.Fatalf("expected rustfs->ax-facade read event, got %+v", evs[1])
	}
}
