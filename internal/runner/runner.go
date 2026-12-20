package runner

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/chazlarson/media-scripts/internal/config"
)

// LogEntry is a single timestamped log line emitted by a running script.
type LogEntry struct {
	Time    string `json:"time"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

// JobState represents an active or completed script run.
type JobState struct {
	ID          string     `json:"id"`
	ScriptID    string     `json:"script_id"`
	ScriptName  string     `json:"script_name"`
	Category    string     `json:"category"`
	Status      string     `json:"status"` // running | completed | failed | cancelled
	StartedAt   time.Time  `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	Error       string     `json:"error,omitempty"`
	Current     int        `json:"current"`
	Total       int        `json:"total"`
	ProgressMsg string     `json:"progress_msg,omitempty"`
	Logs        []LogEntry `json:"logs"`
}

// Event is pushed to SSE subscribers for live Web UI updates.
type Event struct {
	Type        string    `json:"type"` // log | progress | status
	JobID       string    `json:"job_id"`
	Log         *LogEntry `json:"log,omitempty"`
	Current     int       `json:"current,omitempty"`
	Total       int       `json:"total,omitempty"`
	ProgressMsg string    `json:"progress_msg,omitempty"`
	Status      string    `json:"status,omitempty"`
	Error       string    `json:"error,omitempty"`
}

// Manager coordinates background script executions for the Web UI.
type Manager struct {
	Registry *Registry

	mu      sync.RWMutex
	jobs    map[string]*jobRecord
	order   []string
	nextSeq int
}

type jobRecord struct {
	mu     sync.RWMutex
	state  JobState
	cancel context.CancelFunc
	subs   map[chan Event]struct{}
}

func NewManager(reg *Registry) *Manager {
	return &Manager{
		Registry: reg,
		jobs:     make(map[string]*jobRecord),
	}
}

// Start launches a script asynchronously and returns its job ID.
func (m *Manager) Start(scriptID string, cfg *config.Config, workDir string, params map[string]string) (*JobState, error) {
	def, err := m.Registry.Lookup(scriptID)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	m.nextSeq++
	jobID := fmt.Sprintf("job-%d-%d", time.Now().Unix(), m.nextSeq)
	ctx, cancel := context.WithCancel(context.Background())
	rec := &jobRecord{
		state: JobState{
			ID:         jobID,
			ScriptID:   def.ID,
			ScriptName: def.Name,
			Category:   def.Category,
			Status:     "running",
			StartedAt:  time.Now(),
			Logs:       []LogEntry{},
		},
		cancel: cancel,
		subs:   make(map[chan Event]struct{}),
	}
	m.jobs[jobID] = rec
	m.order = append([]string{jobID}, m.order...)
	if len(m.order) > 50 {
		old := m.order[len(m.order)-1]
		m.order = m.order[:len(m.order)-1]
		delete(m.jobs, old)
	}
	m.mu.Unlock()

	env := NewEnv(cfg, workDir, params,
		func(level, msg string) {
			entry := LogEntry{
				Time:    time.Now().Format("15:04:05"),
				Level:   level,
				Message: msg,
			}
			rec.mu.Lock()
			rec.state.Logs = append(rec.state.Logs, entry)
			if len(rec.state.Logs) > 5000 {
				rec.state.Logs = rec.state.Logs[len(rec.state.Logs)-5000:]
			}
			rec.broadcastLocked(Event{Type: "log", JobID: jobID, Log: &entry})
			rec.mu.Unlock()
		},
		func(current, total int, msg string) {
			rec.mu.Lock()
			rec.state.Current = current
			rec.state.Total = total
			rec.state.ProgressMsg = msg
			rec.broadcastLocked(Event{Type: "progress", JobID: jobID, Current: current, Total: total, ProgressMsg: msg})
			rec.mu.Unlock()
		},
	)

	go func() {
		defer cancel()
		env.Logf("Starting %s (%s)...", def.Name, def.ID)
		runErr := def.Run(ctx, env)
		now := time.Now()

		rec.mu.Lock()
		rec.state.FinishedAt = &now
		if ctx.Err() == context.Canceled {
			rec.state.Status = "cancelled"
			rec.state.Error = "cancelled by user"
		} else if runErr != nil {
			rec.state.Status = "failed"
			rec.state.Error = runErr.Error()
			entry := LogEntry{Time: now.Format("15:04:05"), Level: "error", Message: "FAILED: " + runErr.Error()}
			rec.state.Logs = append(rec.state.Logs, entry)
			rec.broadcastLocked(Event{Type: "log", JobID: jobID, Log: &entry})
		} else {
			rec.state.Status = "completed"
			entry := LogEntry{Time: now.Format("15:04:05"), Level: "info", Message: fmt.Sprintf("Completed %s in %s.", def.ID, now.Sub(rec.state.StartedAt).Round(time.Millisecond))}
			rec.state.Logs = append(rec.state.Logs, entry)
			rec.broadcastLocked(Event{Type: "log", JobID: jobID, Log: &entry})
		}
		rec.broadcastLocked(Event{Type: "status", JobID: jobID, Status: rec.state.Status, Error: rec.state.Error})
		rec.mu.Unlock()
	}()

	cp := rec.snapshot()
	return &cp, nil
}

func (m *Manager) Cancel(jobID string) error {
	m.mu.RLock()
	rec, ok := m.jobs[jobID]
	m.mu.RUnlock()
	if !ok {
		return fmt.Errorf("job %q not found", jobID)
	}
	rec.cancel()
	return nil
}

func (m *Manager) Get(jobID string) (*JobState, bool) {
	m.mu.RLock()
	rec, ok := m.jobs[jobID]
	m.mu.RUnlock()
	if !ok {
		return nil, false
	}
	cp := rec.snapshot()
	return &cp, true
}

func (m *Manager) List() []JobState {
	m.mu.RLock()
	ids := append([]string(nil), m.order...)
	recs := make([]*jobRecord, 0, len(ids))
	for _, id := range ids {
		if r, ok := m.jobs[id]; ok {
			recs = append(recs, r)
		}
	}
	m.mu.RUnlock()

	out := make([]JobState, 0, len(recs))
	for _, r := range recs {
		snap := r.snapshot()
		// Omit full logs in list summaries for bandwidth
		snap.Logs = nil
		out = append(out, snap)
	}
	return out
}

func (m *Manager) Subscribe(jobID string) (JobState, <-chan Event, func(), error) {
	m.mu.RLock()
	rec, ok := m.jobs[jobID]
	m.mu.RUnlock()
	if !ok {
		return JobState{}, nil, nil, fmt.Errorf("job %q not found", jobID)
	}
	ch := make(chan Event, 128)
	rec.mu.Lock()
	snap := rec.snapshotLocked()
	rec.subs[ch] = struct{}{}
	rec.mu.Unlock()

	unsub := func() {
		rec.mu.Lock()
		delete(rec.subs, ch)
		close(ch)
		rec.mu.Unlock()
	}
	return snap, ch, unsub, nil
}

func (r *jobRecord) snapshot() JobState {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.snapshotLocked()
}

func (r *jobRecord) snapshotLocked() JobState {
	cp := r.state
	cp.Logs = append([]LogEntry(nil), r.state.Logs...)
	return cp
}

func (r *jobRecord) broadcastLocked(ev Event) {
	for ch := range r.subs {
		select {
		case ch <- ev:
		default:
			// drop if subscriber is too slow
		}
	}
}
