package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	ateenvv1alpha "github.com/agent-substrate/env/proto/ateenv/v1alpha"
	"github.com/google/ax/client"
	"github.com/google/ax/pkg/apis/v1alpha1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
)

// RunStatus represents the lifecycle state of an async agent run.
type RunStatus string

const (
	StatusPending   RunStatus = "pending"
	StatusRunning   RunStatus = "running"
	StatusSucceeded RunStatus = "succeeded"
	StatusFailed    RunStatus = "failed"
)

// RunRequest is the JSON payload accepted by POST /runs.
type RunRequest struct {
	Agent    string `json:"agent"`
	Topic    string `json:"topic"`
	Prompt   string `json:"prompt"`
	Provider string `json:"provider,omitempty"`
	DryRun   bool   `json:"dry_run,omitempty"`
	KeepWarm bool   `json:"keep_warm,omitempty"`
	TaskName string `json:"task_name,omitempty"`
}

// RunRecord is the JSON payload returned by GET /runs/{id}.
type RunRecord struct {
	RunID       string    `json:"run_id"`
	Status      RunStatus `json:"status"`
	Agent       string    `json:"agent"`
	TaskName    string    `json:"task_name,omitempty"`
	Output      string    `json:"output,omitempty"`
	ArtifactKey string    `json:"artifact_key,omitempty"`
	Error       string    `json:"error,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	FinishedAt  time.Time `json:"finished_at,omitempty"`
}

// TaskController suspends and resumes warm AX tasks.
type TaskController interface {
	SuspendTask(ctx context.Context, name string) (string, error)
	ResumeTask(ctx context.Context, name string) (string, error)
}

// Runner executes an agent request and returns its markdown output.
type Runner interface {
	Run(ctx context.Context, runID string, req RunRequest) (string, error)
}

// Config holds runtime settings loaded from environment variables.
type Config struct {
	ListenAddr      string
	AXServerURL     string
	RouterAddr      string
	TrustBundlePath string
	CertBundlePath  string
	Atespace        string
	APIKey          string
	ResearcherImage string
	WriterImage     string
	RustFSEndpoint  string
	RustFSAccessKey string
	RustFSSecretKey string
	RustFSBucket    string
	RunTimeout      time.Duration
}

func loadConfig() Config {
	return Config{
		ListenAddr:      envOr("LISTEN_ADDR", ":8080"),
		AXServerURL:     envOr("AX_SERVER", "http://ax-server.ax-system.svc.cluster.local:8080"),
		RouterAddr:      envOr("ATENET_ROUTER_ADDR", "atenet-router.ate-system.svc:443"),
		TrustBundlePath: envOr("TRUST_BUNDLE_PATH", "/run/servicedns-ca/trust-bundle.pem"),
		CertBundlePath:  envOr("CERT_BUNDLE_PATH", "/run/podidentity.podcert.ate.dev/credential-bundle.pem"),
		Atespace:        envOr("AX_ATESPACE", "default"),
		APIKey:          os.Getenv("AX_FACADE_API_KEY"),
		ResearcherImage: os.Getenv("RESEARCHER_IMAGE"),
		WriterImage:     os.Getenv("WRITER_IMAGE"),
		RustFSEndpoint:  os.Getenv("RUSTFS_ENDPOINT"),
		RustFSAccessKey: envOr("RUSTFS_ACCESS_KEY", "rustfsadmin"),
		RustFSSecretKey: envOr("RUSTFS_SECRET_KEY", "rustfsadmin"),
		RustFSBucket:    envOr("RUSTFS_BUCKET", "agent-artifacts"),
		RunTimeout:      5 * time.Minute,
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// Server serves the async REST API backed by a Runner.
// ponytail: in-memory run map; single-replica ceiling, move to ax-postgres for HA.
type Server struct {
	apiKey     string
	runner     Runner
	runTimeout time.Duration
	hub        *eventHub
	artifacts  ArtifactStore
	tasks      TaskController

	mu   sync.RWMutex
	runs map[string]*RunRecord
}

func NewServer(apiKey string, runner Runner, runTimeout time.Duration) *Server {
	if runTimeout <= 0 {
		runTimeout = 5 * time.Minute
	}
	return &Server{
		apiKey:     apiKey,
		runner:     runner,
		runTimeout: runTimeout,
		hub:        newEventHub(),
		artifacts:  newMemoryArtifactStore(),
		runs:       make(map[string]*RunRecord),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /runs", s.withAuth(s.handleCreateRun))
	mux.HandleFunc("GET /runs/{id}", s.withAuth(s.handleGetRun))
	mux.HandleFunc("GET /runs/{id}/events", s.withAuth(s.handleRunEvents))
	mux.HandleFunc("GET /artifacts", s.withAuth(s.handleListArtifacts))
	mux.HandleFunc("GET /artifacts/{key}", s.withAuth(s.handleGetArtifact))
	mux.HandleFunc("DELETE /artifacts/{key}", s.withAuth(s.handleDeleteArtifact))
	mux.HandleFunc("POST /tasks/{name}/suspend", s.withAuth(s.handleTaskAction(true)))
	mux.HandleFunc("POST /tasks/{name}/resume", s.withAuth(s.handleTaskAction(false)))
	return mux
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.apiKey == "" {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "server auth not configured"})
			return
		}
		auth := r.Header.Get("Authorization")
		const prefix = "Bearer "
		var token string
		switch {
		case strings.HasPrefix(auth, prefix):
			token = strings.TrimPrefix(auth, prefix)
		case r.Method == http.MethodGet && r.URL.Query().Get("token") != "":
			token = r.URL.Query().Get("token")
		default:
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing bearer token"})
			return
		}
		if subtle.ConstantTimeCompare([]byte(token), []byte(s.apiKey)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid bearer token"})
			return
		}
		next(w, r)
	}
}

func (s *Server) handleCreateRun(w http.ResponseWriter, r *http.Request) {
	var req RunRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	if err := validateRunRequest(req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	runID, err := newRunID()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to generate run_id"})
		return
	}

	suffix := "wri"
	if req.Agent == "researcher" {
		suffix = "res"
	}
	taskName := fmt.Sprintf("run-%s-%s", runID, suffix)
	if req.TaskName != "" && req.Agent != "pipeline" {
		taskName = req.TaskName
	}
	rec := &RunRecord{
		RunID:     runID,
		Status:    StatusPending,
		Agent:     req.Agent,
		TaskName:  taskName,
		CreatedAt: time.Now().UTC(),
	}
	s.mu.Lock()
	s.runs[runID] = rec
	s.mu.Unlock()

	s.hub.emit(runID, RunEvent{
		AXState:   "TASK_STATE_UNSPECIFIED",
		UIState:   "Queued",
		Component: "ax-facade",
		Source:    "ax-ui",
		Target:    "ax-facade",
		Detail:    fmt.Sprintf("Queued %s run", req.Agent),
	})

	go s.executeRun(runID, req)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"run_id": runID,
		"status": StatusPending,
	})
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.RLock()
	rec, ok := s.runs[id]
	var snapshot RunRecord
	if ok {
		snapshot = *rec
	}
	s.mu.RUnlock()

	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "run not found"})
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (s *Server) executeRun(runID string, req RunRequest) {
	defer s.hub.closeStream(runID)

	s.updateRun(runID, func(rec *RunRecord) {
		rec.Status = StatusRunning
	})
	s.hub.emit(runID, RunEvent{
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "ax-server",
		Source:    "ax-facade",
		Target:    "ax-server",
		Detail:    fmt.Sprintf("Dispatching %s task", req.Agent),
	})
	s.hub.emit(runID, RunEvent{
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "ax-postgres",
		Source:    "ax-server",
		Target:    "ax-postgres",
		Detail:    fmt.Sprintf("Recording %s task state", req.Agent),
	})

	ctx, cancel := context.WithTimeout(context.Background(), s.runTimeout)
	defer cancel()

	output, err := s.runner.Run(ctx, runID, req)
	now := time.Now().UTC()

	var artifactKey string
	if err == nil && s.artifacts != nil {
		key := fmt.Sprintf("%s-%s.md", runID, req.Agent)
		if _, saveErr := s.artifacts.Save(ctx, ArtifactMeta{
			Key:       key,
			RunID:     runID,
			Agent:     req.Agent,
			Topic:     req.Topic,
			CreatedAt: now,
		}, []byte(output)); saveErr == nil {
			artifactKey = key
			s.hub.emit(runID, RunEvent{
				AXState:   "TASK_STATE_RUNNING",
				UIState:   "Running",
				Component: "rustfs",
				Source:    "ax-facade",
				Target:    "rustfs",
				Detail:    fmt.Sprintf("Saved artifact %s", key),
			})
		} else {
			log.Printf("warning: failed to save artifact %s: %v", key, saveErr)
		}
	}

	s.updateRun(runID, func(rec *RunRecord) {
		rec.FinishedAt = now
		if err != nil {
			rec.Status = StatusFailed
			rec.Error = err.Error()
			return
		}
		rec.Status = StatusSucceeded
		rec.Output = output
		rec.ArtifactKey = artifactKey
	})

	if err != nil {
		s.hub.emit(runID, RunEvent{
			AXState:   "TASK_STATE_CRASHED",
			UIState:   "Error",
			Component: "ax-pool",
			Source:    "ax-pool",
			Target:    "ax-facade",
			Detail:    err.Error(),
		})
		return
	}
	s.hub.emit(runID, RunEvent{
		AXState:   "RUN_STATE_COMPLETED",
		UIState:   "Done",
		Component: "ax-ui",
		Source:    "ax-facade",
		Target:    "ax-ui",
		Detail:    "Run completed",
	})
}

func (s *Server) updateRun(runID string, fn func(*RunRecord)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.runs[runID]; ok {
		fn(rec)
	}
}

func validateRunRequest(req RunRequest) error {
	switch req.Agent {
	case "researcher", "pipeline":
		if strings.TrimSpace(req.Topic) == "" {
			return errors.New("topic is required for researcher and pipeline")
		}
		if strings.TrimSpace(req.Prompt) == "" {
			return errors.New("prompt is required for researcher and pipeline")
		}
	case "writer":
		if strings.TrimSpace(req.Prompt) == "" && strings.TrimSpace(req.Topic) == "" {
			return errors.New("topic or prompt is required for writer")
		}
	default:
		return errors.New("agent must be one of: researcher, writer, pipeline")
	}
	if req.Provider != "" && req.Provider != "openrouter" && req.Provider != "google" {
		return errors.New("provider must be one of: openrouter, google")
	}
	if req.TaskName != "" {
		if err := validateArtifactKey(req.TaskName); err != nil {
			return errors.New("invalid task_name")
		}
	}
	return nil
}

func newRunID() (string, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

type agentProfile struct {
	image   string
	gateway string
}

// axRunner orchestrates ephemeral AX tasks via ax-server gRPC and ax ssh.
func (s *Server) handleTaskAction(suspend bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.tasks == nil {
			writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "task controller not configured"})
			return
		}
		name := r.PathValue("name")
		if err := validateArtifactKey(name); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid task name"})
			return
		}
		var (
			axState string
			err     error
		)
		if suspend {
			axState, err = s.tasks.SuspendTask(r.Context(), name)
		} else {
			axState, err = s.tasks.ResumeTask(r.Context(), name)
		}
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		uiState := "Resumed"
		if suspend {
			uiState = "Suspended"
		}
		if runID := r.URL.Query().Get("run_id"); runID != "" {
			s.hub.emit(runID, RunEvent{
				AXState:   axState,
				UIState:   uiState,
				Component: "ax-pool",
				Source:    "ax-server",
				Target:    "ax-pool",
				Detail:    fmt.Sprintf("Task %s -> %s", name, axState),
			})
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"task":     name,
			"ax_state": axState,
			"ui_state": uiState,
		})
	}
}

type axRunner struct {
	cfg       Config
	profiles  map[string]agentProfile
	hub       *eventHub
	artifacts ArtifactStore
}

func newAXRunner(cfg Config, hub *eventHub, artifacts ArtifactStore) *axRunner {
	return &axRunner{
		cfg:       cfg,
		hub:       hub,
		artifacts: artifacts,
		profiles: map[string]agentProfile{
			"researcher": {image: cfg.ResearcherImage, gateway: "research-gw"},
			"writer":     {image: cfg.WriterImage, gateway: "writer-gw"},
		},
	}
}

func (r *axRunner) emit(runID string, ev RunEvent) {
	if r.hub != nil && runID != "" {
		r.hub.emit(runID, ev)
	}
}

func (r *axRunner) SuspendTask(ctx context.Context, name string) (string, error) {
	axClient, conn, err := client.Dial(ctx, client.Options{ServerURL: r.cfg.AXServerURL})
	if err != nil {
		return "", fmt.Errorf("dialing ax-server: %w", err)
	}
	defer conn.Close()
	if _, err := axClient.SuspendTask(ctx, &v1alpha1.SuspendTaskRequest{Name: name, Atespace: r.cfg.Atespace}); err != nil {
		return "", err
	}
	return "TASK_STATE_SUSPENDED", nil
}

func (r *axRunner) ResumeTask(ctx context.Context, name string) (string, error) {
	axClient, conn, err := client.Dial(ctx, client.Options{ServerURL: r.cfg.AXServerURL})
	if err != nil {
		return "", fmt.Errorf("dialing ax-server: %w", err)
	}
	defer conn.Close()
	if _, err := axClient.ResumeTask(ctx, &v1alpha1.ResumeTaskRequest{Name: name, Atespace: r.cfg.Atespace}); err != nil {
		return "", err
	}
	return "TASK_STATE_RESUMING", nil
}

func (r *axRunner) Run(ctx context.Context, runID string, req RunRequest) (string, error) {
	switch req.Agent {
	case "researcher":
		return r.runResearcher(ctx, runID, req, req.KeepWarm, req.TaskName)
	case "writer":
		seed := fmt.Sprintf("# %s\n\n%s\n", req.Topic, req.Prompt)
		return r.runWriter(ctx, runID, seed, req.Provider, req.DryRun, req.KeepWarm, req.TaskName)
	case "pipeline":
		researchOut, err := r.runResearcher(ctx, runID, req, req.KeepWarm, "")
		if err != nil {
			return "", fmt.Errorf("researcher stage: %w", err)
		}
		r.handoffResearchToWriter(ctx, runID, req.Topic, researchOut)
		return r.runWriter(ctx, runID, researchOut, req.Provider, req.DryRun, req.KeepWarm, req.TaskName)
	default:
		return "", fmt.Errorf("unsupported agent %q", req.Agent)
	}
}

func (r *axRunner) emitIngress(runID, taskName, ingressDetail, agentLabel string) {
	r.emit(runID, RunEvent{
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "atenet-router",
		Source:    "ax-facade",
		Target:    "atenet-router",
		Detail:    ingressDetail,
	})
	r.emit(runID, RunEvent{
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "ate-idp-server",
		Source:    "ate-idp-server",
		Target:    "atenet-router",
		Detail:    "SPIFFE mTLS identity verified",
	})
	r.emit(runID, RunEvent{
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "ax-pool",
		Source:    "atenet-router",
		Target:    "ax-pool",
		Detail:    fmt.Sprintf("ateenv exec -> %s", taskName),
	})
	r.emit(runID, RunEvent{
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "ax-pool",
		Detail:    fmt.Sprintf("Executing %s in gVisor", agentLabel),
	})
}

func (r *axRunner) emitEgressAndLLM(runID, taskName, provider, gateway string, dryRun bool) {
	if dryRun {
		return
	}
	egressTarget := "openrouter.ai"
	if provider == "google" {
		egressTarget = "generativelanguage.googleapis.com"
	}
	r.emit(runID, RunEvent{
		TaskName:  taskName,
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "atenet-egress",
		Source:    "ax-pool",
		Target:    "atenet-egress",
		Detail:    fmt.Sprintf("Secret-swapped LLM egress -> %s (%s)", egressTarget, gateway),
	})
	r.emit(runID, RunEvent{
		TaskName:  taskName,
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "llm",
		Source:    "atenet-egress",
		Target:    "llm",
		Detail:    fmt.Sprintf("HTTPS -> %s", egressTarget),
	})
	r.emit(runID, RunEvent{
		TaskName:  taskName,
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "atenet-egress",
		Source:    "llm",
		Target:    "atenet-egress",
		Detail:    fmt.Sprintf("LLM response <- %s", egressTarget),
	})
	r.emit(runID, RunEvent{
		TaskName:  taskName,
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "ax-pool",
		Source:    "atenet-egress",
		Target:    "ax-pool",
		Detail:    fmt.Sprintf("Delivered LLM response -> %s", taskName),
	})
}

func (r *axRunner) emitGuestOutputReturn(runID, taskName string) {
	r.emit(runID, RunEvent{
		TaskName:  taskName,
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "atenet-router",
		Source:    "ax-pool",
		Target:    "atenet-router",
		Detail:    fmt.Sprintf("mTLS guest output <- %s", taskName),
	})
	r.emit(runID, RunEvent{
		TaskName:  taskName,
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "ax-facade",
		Source:    "atenet-router",
		Target:    "ax-facade",
		Detail:    fmt.Sprintf("Received output from %s", taskName),
	})
}

func (r *axRunner) emitSnapshotRestore(runID, taskName string) {
	r.emit(runID, RunEvent{
		TaskName:  taskName,
		AXState:   "TASK_STATE_RESUMING",
		UIState:   "Resumed",
		Component: "rustfs",
		Source:    "rustfs",
		Target:    "ate-api-server",
		Detail:    fmt.Sprintf("Restoring snapshot for %s", taskName),
	})
}

func (r *axRunner) emitSnapshotCheckpoint(runID, taskName string) {
	r.emit(runID, RunEvent{
		TaskName:  taskName,
		AXState:   "TASK_STATE_SUSPENDING",
		UIState:   "Suspended",
		Component: "rustfs",
		Source:    "ate-api-server",
		Target:    "rustfs",
		Detail:    fmt.Sprintf("Checkpointing snapshot for %s", taskName),
	})
}

func (r *axRunner) emitTaskDeleted(runID, taskName string) {
	r.emit(runID, RunEvent{
		TaskName:  taskName,
		AXState:   "TASK_STATE_DELETING",
		UIState:   "Done",
		Component: "ax-pool",
		Source:    "ax-server",
		Target:    "ax-pool",
		Detail:    fmt.Sprintf("Deleted ephemeral actor %s", taskName),
	})
}

func (r *axRunner) handoffResearchToWriter(ctx context.Context, runID, topic, researchOut string) {
	if r.artifacts == nil {
		return
	}
	key := fmt.Sprintf("%s-research.md", runID)
	if _, err := r.artifacts.Save(ctx, ArtifactMeta{
		Key:       key,
		RunID:     runID,
		Agent:     "researcher",
		Topic:     topic,
		CreatedAt: time.Now().UTC(),
	}, []byte(researchOut)); err != nil {
		log.Printf("warning: failed to save intermediate research artifact %s: %v", key, err)
		return
	}
	r.emit(runID, RunEvent{
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "rustfs",
		Source:    "ax-facade",
		Target:    "rustfs",
		Detail:    fmt.Sprintf("Saved intermediate research %s", key),
	})
	r.emit(runID, RunEvent{
		AXState:   "TASK_STATE_RUNNING",
		UIState:   "Running",
		Component: "ax-facade",
		Source:    "rustfs",
		Target:    "ax-facade",
		Detail:    fmt.Sprintf("Loaded %s for writer", key),
	})
}

func (r *axRunner) runResearcher(ctx context.Context, runID string, req RunRequest, keepWarm bool, existingTask string) (string, error) {
	taskName := existingTask
	reuse := taskName != ""
	if !reuse {
		taskName = fmt.Sprintf("run-%s-res", runID)
	}
	return r.withTask(ctx, runID, taskName, "researcher", keepWarm, reuse, func() (string, error) {
		r.emitIngress(runID, taskName, fmt.Sprintf("mTLS :443 ingress -> %s", taskName), "researcher")
		args := []string{
			"python3", "/app/agent.py",
			"--topic", req.Topic,
			"--prompt", req.Prompt,
			"--out", "/workspace/research-package",
		}
		if req.Provider == "google" {
			args = append(args, "--model", "gemini-3.5-flash-lite")
		}
		if req.DryRun {
			args = append(args, "--dry-run")
		}
		if _, err := r.axSSH(ctx, taskName, args...); err != nil {
			return "", err
		}
		r.emitEgressAndLLM(runID, taskName, req.Provider, "research-gw", req.DryRun)
		out, sshErr := r.axSSH(ctx, taskName, "sh", "-c", "cat /workspace/research-package/*.md")
		if sshErr == nil {
			r.emitGuestOutputReturn(runID, taskName)
		}
		return out, sshErr
	})
}

func (r *axRunner) runWriter(ctx context.Context, runID, sourceMarkdown, provider string, dryRun, keepWarm bool, existingTask string) (string, error) {
	taskName := existingTask
	reuse := taskName != ""
	if !reuse {
		taskName = fmt.Sprintf("run-%s-wri", runID)
	}
	return r.withTask(ctx, runID, taskName, "writer", keepWarm, reuse, func() (string, error) {
		r.emitIngress(runID, taskName, fmt.Sprintf("mTLS :443 seed + exec -> %s", taskName), "writer")
		srcDir := fmt.Sprintf("/workspace/research-package-%s", runID)
		outDir := fmt.Sprintf("/workspace/output-%s", runID)
		if _, err := r.axSSH(ctx, taskName, "mkdir", "-p", srcDir, outDir); err != nil {
			return "", fmt.Errorf("preparing workspace dirs: %w", err)
		}
		if err := r.writeGuestFile(ctx, taskName, srcDir+"/00-index.md", []byte(sourceMarkdown)); err != nil {
			return "", fmt.Errorf("seeding research package: %w", err)
		}
		args := []string{
			"python3", "/app/run_writer.py",
			"--source-dir", srcDir,
			"--out-dir", outDir,
			"--workdir", "/workspace",
		}
		if provider == "google" {
			args = append(args, "--provider", "google", "--model", "gemini-3.5-flash-lite")
		}
		if dryRun {
			args = append(args, "--dry-run")
		}
		if _, err := r.axSSH(ctx, taskName, args...); err != nil {
			return "", err
		}
		r.emitEgressAndLLM(runID, taskName, provider, "writer-gw", dryRun)
		out, sshErr := r.axSSH(ctx, taskName, "sh", "-c", fmt.Sprintf("cat %s/*.md", outDir))
		if sshErr == nil {
			r.emitGuestOutputReturn(runID, taskName)
		}
		return out, sshErr
	})
}

// withTask creates (or reuses if reuse=true), resumes, runs fn, and either suspends (if keepWarm) or deletes the task.
func (r *axRunner) withTask(ctx context.Context, runID, taskName, profileKey string, keepWarm, reuse bool, fn func() (string, error)) (string, error) {
	prof, ok := r.profiles[profileKey]
	if !ok || prof.image == "" {
		return "", fmt.Errorf("image for %q is not configured", profileKey)
	}

	axClient, conn, err := client.Dial(ctx, client.Options{ServerURL: r.cfg.AXServerURL})
	if err != nil {
		return "", fmt.Errorf("dialing ax-server: %w", err)
	}
	defer conn.Close()

	needCreate := true
	if reuse {
		if existing, getErr := axClient.GetTask(ctx, &v1alpha1.GetTaskRequest{
			Name:     taskName,
			Atespace: r.cfg.Atespace,
		}); getErr == nil && existing != nil {
			needCreate = false
			st, ui := mapAXTaskState(existing.GetStatus().GetState())
			r.emit(runID, RunEvent{
				TaskName:  taskName,
				AXState:   st,
				UIState:   ui,
				Component: "ax-pool",
				Source:    "ax-server",
				Target:    "ax-pool",
				Detail:    fmt.Sprintf("Reusing warm actor %s (%s)", taskName, profileKey),
			})
		}
	}

	if needCreate {
		r.emit(runID, RunEvent{
			TaskName:  taskName,
			AXState:   "TASK_STATE_RUNNING",
			UIState:   "Running",
			Component: "ate-api-server",
			Source:    "ax-server",
			Target:    "ate-api-server",
			Detail:    fmt.Sprintf("Scheduling %s via substrate API", taskName),
		})
		r.emit(runID, RunEvent{
			TaskName:  taskName,
			AXState:   "TASK_STATE_RUNNING",
			UIState:   "Running",
			Component: "ate-idp-server",
			Source:    "ate-idp-server",
			Target:    "ate-api-server",
			Detail:    fmt.Sprintf("Issuing JWT & CA cert for %s", taskName),
		})
		r.emit(runID, RunEvent{
			TaskName:  taskName,
			AXState:   "TASK_STATE_RUNNING",
			UIState:   "Running",
			Component: "ax-pool",
			Source:    "ate-api-server",
			Target:    "ax-pool",
			Detail:    fmt.Sprintf("Dispatching %s (%s) to atelet", taskName, profileKey),
		})
		r.emit(runID, RunEvent{
			TaskName:  taskName,
			AXState:   "TASK_STATE_RUNNING",
			UIState:   "Running",
			Component: "ate-registry",
			Source:    "ax-pool",
			Target:    "ate-registry",
			Detail:    fmt.Sprintf("Requesting %s OCI image", profileKey),
		})
		created, err := axClient.CreateTask(ctx, &v1alpha1.CreateTaskRequest{
			Task: &v1alpha1.Task{
				Metadata: &v1alpha1.ObjectMeta{
					Name:     taskName,
					Atespace: r.cfg.Atespace,
				},
				Spec: &v1alpha1.TaskSpec{
					Debug: true,
					Gateway: &v1alpha1.GatewayRef{
						Name: prof.gateway,
					},
					Profile: &v1alpha1.Profile{
						Image: prof.image,
						Resources: &v1alpha1.ResourcesSpec{
							Limits: &v1alpha1.ResourceList{
								Cpu:    "250m",
								Memory: "256Mi",
							},
						},
					},
					Env: []*v1alpha1.EnvVar{
						{Name: "OPENROUTER_API_KEY", Value: "placeholder"},
						{Name: "GEMINI_API_KEY", Value: "placeholder"},
					},
					Commands: []string{"sleep", "infinity"},
				},
			},
		})
		if err != nil {
			return "", fmt.Errorf("CreateTask %s: %w", taskName, err)
		}
		initAX, initUI := mapAXTaskState(created.GetStatus().GetState())
		if created.GetStatus().GetState() == v1alpha1.TaskState_TASK_STATE_UNSPECIFIED {
			initAX, initUI = "TASK_STATE_SUSPENDED", "Suspended"
		}
		r.emit(runID, RunEvent{
			TaskName:  taskName,
			AXState:   "TASK_STATE_RUNNING",
			UIState:   "Running",
			Component: "ax-pool",
			Source:    "ate-registry",
			Target:    "ax-pool",
			Detail:    fmt.Sprintf("Pulling %s image", profileKey),
		})
		r.emit(runID, RunEvent{
			TaskName:  taskName,
			AXState:   initAX,
			UIState:   initUI,
			Component: "ax-pool",
			Source:    "ate-api-server",
			Target:    "ax-pool",
			Detail:    fmt.Sprintf("Provisioned %s (%s) via atelet", taskName, profileKey),
		})
		r.emit(runID, RunEvent{
			TaskName:  taskName,
			AXState:   initAX,
			UIState:   initUI,
			Component: "ax-pool",
			Source:    "ax-server",
			Target:    "ax-pool",
			Detail:    fmt.Sprintf("Created %s (%s)", taskName, profileKey),
		})
	}

	defer func() {
		cleanCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if keepWarm {
			if _, err := axClient.SuspendTask(cleanCtx, &v1alpha1.SuspendTaskRequest{
				Name:     taskName,
				Atespace: r.cfg.Atespace,
			}); err == nil {
				r.emit(runID, RunEvent{
					TaskName:  taskName,
					AXState:   "TASK_STATE_SUSPENDING",
					UIState:   "Suspended",
					Component: "ate-api-server",
					Source:    "ax-server",
					Target:    "ate-api-server",
					Detail:    fmt.Sprintf("Suspending %s via substrate API", taskName),
				})
				r.emitSnapshotCheckpoint(runID, taskName)
				r.emit(runID, RunEvent{
					TaskName:  taskName,
					AXState:   "TASK_STATE_SUSPENDED",
					UIState:   "Suspended",
					Component: "ax-pool",
					Source:    "ax-server",
					Target:    "ax-pool",
					Detail:    fmt.Sprintf("Suspended warm actor %s", taskName),
				})
				return
			}
		}
		_, _ = axClient.DeleteTask(cleanCtx, &v1alpha1.DeleteTaskRequest{
			Name:     taskName,
			Atespace: r.cfg.Atespace,
		})
		r.emitTaskDeleted(runID, taskName)
	}()

	r.emit(runID, RunEvent{
		TaskName:  taskName,
		AXState:   "TASK_STATE_RESUMING",
		UIState:   "Resumed",
		Component: "ate-api-server",
		Source:    "ax-server",
		Target:    "ate-api-server",
		Detail:    fmt.Sprintf("Resuming %s via substrate API", taskName),
	})
	if reuse && !needCreate {
		r.emitSnapshotRestore(runID, taskName)
	}
	r.emit(runID, RunEvent{
		TaskName:  taskName,
		AXState:   "TASK_STATE_RESUMING",
		UIState:   "Resumed",
		Component: "ax-pool",
		Source:    "ate-api-server",
		Target:    "ax-pool",
		Detail:    fmt.Sprintf("atelet resuming %s in gVisor", taskName),
	})
	resumed, err := axClient.ResumeTask(ctx, &v1alpha1.ResumeTaskRequest{
		Name:     taskName,
		Atespace: r.cfg.Atespace,
	})
	if err != nil {
		return "", fmt.Errorf("ResumeTask %s: %w", taskName, err)
	}
	resAX, resUI := mapAXTaskState(resumed.GetStatus().GetState())
	if resumed.GetStatus().GetState() == v1alpha1.TaskState_TASK_STATE_UNSPECIFIED {
		resAX, resUI = "TASK_STATE_RUNNING", "Running"
	}
	r.emit(runID, RunEvent{
		TaskName:  taskName,
		AXState:   resAX,
		UIState:   resUI,
		Component: "ax-pool",
		Source:    "ax-server",
		Target:    "ax-pool",
		Detail:    fmt.Sprintf("Actor %s ready", taskName),
	})

	return fn()
}

func (r *axRunner) dialGuest(taskName string) (*grpc.ClientConn, error) {
	tlsCfg, err := loadRouterMTLS(r.cfg.TrustBundlePath, r.cfg.CertBundlePath)
	if err != nil {
		return nil, fmt.Errorf("loading router mTLS certs: %w", err)
	}
	targetActor := fmt.Sprintf("%s/%s", r.cfg.Atespace, taskName)
	conn, err := grpc.NewClient(
		r.cfg.RouterAddr,
		grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)),
		grpc.WithChainUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			return invoker(metadata.AppendToOutgoingContext(ctx, "ate-target-actor", targetActor), method, req, reply, cc, opts...)
		}),
		grpc.WithChainStreamInterceptor(func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
			return streamer(metadata.AppendToOutgoingContext(ctx, "ate-target-actor", targetActor), desc, cc, method, opts...)
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("dialing atenet-router: %w", err)
	}
	return conn, nil
}

func (r *axRunner) writeGuestFile(ctx context.Context, taskName, path string, data []byte) error {
	conn, err := r.dialGuest(taskName)
	if err != nil {
		return err
	}
	defer conn.Close()

	fsClient := ateenvv1alpha.NewFileSystemServiceClient(conn)
	stream, err := fsClient.WriteFile(ctx)
	if err != nil {
		return err
	}
	if err := stream.Send(&ateenvv1alpha.WriteFileRequest{
		Path:  path,
		Mode:  0644,
		Chunk: data,
	}); err != nil {
		return err
	}
	_, err = stream.CloseAndRecv()
	return err
}

func (r *axRunner) axSSH(ctx context.Context, taskName string, command ...string) (string, error) {
	conn, err := r.dialGuest(taskName)
	if err != nil {
		return "", err
	}
	defer conn.Close()

	procClient := ateenvv1alpha.NewProcessServiceClient(conn)
	proc, err := procClient.StartProcess(ctx, &ateenvv1alpha.StartProcessRequest{
		Command: command,
	})
	if err != nil {
		return "", fmt.Errorf("StartProcess %s: %w", taskName, err)
	}
	pid := proc.GetProcessId()

	stream, err := procClient.StreamProcessOutput(ctx, &ateenvv1alpha.StreamProcessOutputRequest{
		ProcessId: pid,
		Follow:    true,
	})
	if err != nil {
		return "", fmt.Errorf("StreamProcessOutput %s: %w", taskName, err)
	}

	var stdout, stderr bytes.Buffer
	for {
		out, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("receiving output %s: %w", taskName, err)
		}
		if len(out.GetStdout()) > 0 {
			stdout.Write(out.GetStdout())
		}
		if len(out.GetStderr()) > 0 {
			stderr.Write(out.GetStderr())
		}
		if exit := out.GetExit(); exit != nil {
			if exit.GetExitCode() != 0 {
				return "", fmt.Errorf("command exited %d: %s", exit.GetExitCode(), strings.TrimSpace(stderr.String()))
			}
			return stdout.String(), nil
		}
	}
	return stdout.String(), nil
}

func loadRouterMTLS(trustPath, certPath string) (*tls.Config, error) {
	trustPEM, err := os.ReadFile(trustPath)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(trustPEM) {
		return nil, errors.New("no certificates in trust bundle")
	}
	credPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, err
	}
	cert, err := tls.X509KeyPair(credPEM, credPEM)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		RootCAs:      roots,
		Certificates: []tls.Certificate{cert},
	}, nil
}

func main() {
	cfg := loadConfig()
	if cfg.APIKey == "" {
		log.Fatal("AX_FACADE_API_KEY must be set")
	}
	srv := NewServer(cfg.APIKey, nil, cfg.RunTimeout)
	if cfg.RustFSEndpoint != "" {
		store, err := newRustFSStore(context.Background(), cfg.RustFSEndpoint, cfg.RustFSAccessKey, cfg.RustFSSecretKey, cfg.RustFSBucket)
		if err != nil {
			log.Printf("warning: rustfs unavailable (%v); using in-memory artifact store", err)
		} else {
			srv.artifacts = store
			log.Printf("connected to rustfs artifact store at %s/%s", cfg.RustFSEndpoint, cfg.RustFSBucket)
		}
	}
	runner := newAXRunner(cfg, srv.hub, srv.artifacts)
	srv.runner = runner
	srv.tasks = runner
	log.Printf("ax-facade listening on %s (ax-server=%s)", cfg.ListenAddr, cfg.AXServerURL)
	if err := http.ListenAndServe(cfg.ListenAddr, srv.Handler()); err != nil {
		log.Fatalf("http server failed: %v", err)
	}
}
