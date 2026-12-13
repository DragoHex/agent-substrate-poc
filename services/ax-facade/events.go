package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/google/ax/pkg/apis/v1alpha1"
)

// RunEvent represents a single real-time architectural transition in a run.
type RunEvent struct {
	Seq        int       `json:"seq"`
	RunID      string    `json:"run_id"`
	TaskName   string    `json:"task_name,omitempty"`
	AXState    string    `json:"ax_state"`
	UIState    string    `json:"ui_state"`
	Component  string    `json:"component"`
	Source     string    `json:"source,omitempty"`
	Target     string    `json:"target,omitempty"`
	Detail     string    `json:"detail,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
	DurationMS int64     `json:"duration_ms"`
}

// mapAXTaskState maps real AX v1alpha1.TaskState values to UI state labels.
func mapAXTaskState(state v1alpha1.TaskState) (string, string) {
	switch state {
	case v1alpha1.TaskState_TASK_STATE_RESUMING:
		return "TASK_STATE_RESUMING", "Resumed"
	case v1alpha1.TaskState_TASK_STATE_RUNNING:
		return "TASK_STATE_RUNNING", "Running"
	case v1alpha1.TaskState_TASK_STATE_SUSPENDING:
		return "TASK_STATE_SUSPENDING", "Suspended"
	case v1alpha1.TaskState_TASK_STATE_SUSPENDED:
		return "TASK_STATE_SUSPENDED", "Suspended"
	case v1alpha1.TaskState_TASK_STATE_CRASHED:
		return "TASK_STATE_CRASHED", "Error"
	case v1alpha1.TaskState_TASK_STATE_DELETING:
		return "TASK_STATE_DELETING", "Done"
	case v1alpha1.TaskState_TASK_STATE_REVERTING:
		return "TASK_STATE_REVERTING", "Resumed"
	default:
		return "TASK_STATE_UNSPECIFIED", "Queued"
	}
}

type runStream struct {
	mu      sync.Mutex
	events  []RunEvent
	subs    map[chan RunEvent]struct{}
	closed  bool
	lastAt  time.Time
	created time.Time
}

type eventHub struct {
	mu      sync.Mutex
	streams map[string]*runStream
}

func newEventHub() *eventHub {
	return &eventHub{streams: make(map[string]*runStream)}
}

func (h *eventHub) ensure(runID string) *runStream {
	h.mu.Lock()
	defer h.mu.Unlock()
	st, ok := h.streams[runID]
	if !ok {
		now := time.Now().UTC()
		st = &runStream{
			subs:    make(map[chan RunEvent]struct{}),
			lastAt:  now,
			created: now,
		}
		h.streams[runID] = st
	}
	return st
}

func (h *eventHub) emit(runID string, ev RunEvent) {
	st := h.ensure(runID)
	now := time.Now().UTC()

	st.mu.Lock()
	ev.RunID = runID
	ev.Seq = len(st.events) + 1
	if ev.Timestamp.IsZero() {
		ev.Timestamp = now
	}
	if ev.DurationMS == 0 {
		ev.DurationMS = now.Sub(st.lastAt).Milliseconds()
		if ev.DurationMS < 0 {
			ev.DurationMS = 0
		}
	}
	st.lastAt = ev.Timestamp
	st.events = append(st.events, ev)
	for ch := range st.subs {
		select {
		case ch <- ev:
		default:
		}
	}
	st.mu.Unlock()
}

func (h *eventHub) closeStream(runID string) {
	st := h.ensure(runID)
	st.mu.Lock()
	if !st.closed {
		st.closed = true
		for ch := range st.subs {
			close(ch)
			delete(st.subs, ch)
		}
	}
	st.mu.Unlock()
}

func (h *eventHub) subscribe(runID string) ([]RunEvent, <-chan RunEvent, bool, func()) {
	st := h.ensure(runID)
	st.mu.Lock()
	defer st.mu.Unlock()

	backlog := append([]RunEvent(nil), st.events...)
	if st.closed {
		return backlog, nil, true, func() {}
	}
	ch := make(chan RunEvent, 32)
	st.subs[ch] = struct{}{}
	unsub := func() {
		st.mu.Lock()
		if _, ok := st.subs[ch]; ok {
			delete(st.subs, ch)
			close(ch)
		}
		st.mu.Unlock()
	}
	return backlog, ch, false, unsub
}

func (s *Server) handleRunEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.RLock()
	_, ok := s.runs[id]
	s.mu.RUnlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "run not found"})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	flusher, canFlush := w.(http.Flusher)
	backlog, ch, closed, unsub := s.hub.subscribe(id)
	defer unsub()

	writeEv := func(ev RunEvent) bool {
		payload, err := json.Marshal(ev)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "id: %d\nevent: run_event\ndata: %s\n\n", ev.Seq, payload); err != nil {
			return false
		}
		if canFlush {
			flusher.Flush()
		}
		return true
	}

	for _, ev := range backlog {
		if !writeEv(ev) {
			return
		}
	}
	if closed || ch == nil {
		return
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			if !writeEv(ev) {
				return
			}
		}
	}
}
