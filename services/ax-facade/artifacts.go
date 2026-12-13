package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

var (
	errArtifactNotFound = errors.New("artifact not found")
	errInvalidArtifact  = errors.New("invalid artifact key")
)

// ArtifactMeta describes a centrally stored agent output.
type ArtifactMeta struct {
	Key       string    `json:"key"`
	RunID     string    `json:"run_id"`
	Agent     string    `json:"agent"`
	Topic     string    `json:"topic"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

// ArtifactStore persists and retrieves agent markdown outputs.
type ArtifactStore interface {
	Save(ctx context.Context, meta ArtifactMeta, content []byte) (ArtifactMeta, error)
	List(ctx context.Context) ([]ArtifactMeta, error)
	Get(ctx context.Context, key string) (ArtifactMeta, []byte, error)
	Delete(ctx context.Context, key string) error
}

func validateArtifactKey(key string) error {
	if key == "" || strings.Contains(key, "/") || strings.Contains(key, "\\") || strings.Contains(key, "..") {
		return errInvalidArtifact
	}
	return nil
}

// memoryArtifactStore is an in-memory ArtifactStore for unit tests and local fallback.
type memoryArtifactStore struct {
	mu    sync.RWMutex
	items map[string]storedArtifact
}

type storedArtifact struct {
	meta ArtifactMeta
	data []byte
}

func newMemoryArtifactStore() *memoryArtifactStore {
	return &memoryArtifactStore{items: make(map[string]storedArtifact)}
}

func (m *memoryArtifactStore) Save(_ context.Context, meta ArtifactMeta, content []byte) (ArtifactMeta, error) {
	if err := validateArtifactKey(meta.Key); err != nil {
		return ArtifactMeta{}, err
	}
	if meta.CreatedAt.IsZero() {
		meta.CreatedAt = time.Now().UTC()
	}
	meta.SizeBytes = int64(len(content))
	m.mu.Lock()
	m.items[meta.Key] = storedArtifact{meta: meta, data: append([]byte(nil), content...)}
	m.mu.Unlock()
	return meta, nil
}

func (m *memoryArtifactStore) List(_ context.Context) ([]ArtifactMeta, error) {
	m.mu.RLock()
	out := make([]ArtifactMeta, 0, len(m.items))
	for _, item := range m.items {
		out = append(out, item.meta)
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (m *memoryArtifactStore) Get(_ context.Context, key string) (ArtifactMeta, []byte, error) {
	if err := validateArtifactKey(key); err != nil {
		return ArtifactMeta{}, nil, err
	}
	m.mu.RLock()
	item, ok := m.items[key]
	m.mu.RUnlock()
	if !ok {
		return ArtifactMeta{}, nil, errArtifactNotFound
	}
	return item.meta, append([]byte(nil), item.data...), nil
}

func (m *memoryArtifactStore) Delete(_ context.Context, key string) error {
	if err := validateArtifactKey(key); err != nil {
		return err
	}
	m.mu.Lock()
	_, ok := m.items[key]
	if ok {
		delete(m.items, key)
	}
	m.mu.Unlock()
	if !ok {
		return errArtifactNotFound
	}
	return nil
}

// rustfsStore persists artifacts in an S3-compatible RustFS bucket.
type rustfsStore struct {
	client *minio.Client
	bucket string
}

func newRustFSStore(ctx context.Context, endpoint, accessKey, secretKey, bucket string) (*rustfsStore, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid RUSTFS_ENDPOINT %q", endpoint)
	}
	client, err := minio.New(u.Host, &minio.Options{
		Creds:        credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure:       u.Scheme == "https",
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		return nil, fmt.Errorf("init rustfs client: %w", err)
	}
	exists, err := client.BucketExists(ctx, bucket)
	if err != nil {
		return nil, fmt.Errorf("check bucket %s: %w", bucket, err)
	}
	if !exists {
		if err := client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			return nil, fmt.Errorf("create bucket %s: %w", bucket, err)
		}
	}
	return &rustfsStore{client: client, bucket: bucket}, nil
}

func (r *rustfsStore) Save(ctx context.Context, meta ArtifactMeta, content []byte) (ArtifactMeta, error) {
	if err := validateArtifactKey(meta.Key); err != nil {
		return ArtifactMeta{}, err
	}
	if meta.CreatedAt.IsZero() {
		meta.CreatedAt = time.Now().UTC()
	}
	meta.SizeBytes = int64(len(content))
	_, err := r.client.PutObject(ctx, r.bucket, meta.Key, bytes.NewReader(content), meta.SizeBytes, minio.PutObjectOptions{
		ContentType: "text/markdown; charset=utf-8",
		UserMetadata: map[string]string{
			"run-id": meta.RunID,
			"agent":  meta.Agent,
			"topic":  meta.Topic,
		},
	})
	if err != nil {
		return ArtifactMeta{}, err
	}
	return meta, nil
}

func (r *rustfsStore) List(ctx context.Context) ([]ArtifactMeta, error) {
	out := make([]ArtifactMeta, 0)
	for obj := range r.client.ListObjects(ctx, r.bucket, minio.ListObjectsOptions{WithMetadata: true}) {
		if obj.Err != nil {
			return nil, obj.Err
		}
		out = append(out, ArtifactMeta{
			Key:       obj.Key,
			RunID:     obj.UserMetadata["X-Amz-Meta-Run-Id"],
			Agent:     obj.UserMetadata["X-Amz-Meta-Agent"],
			Topic:     obj.UserMetadata["X-Amz-Meta-Topic"],
			SizeBytes: obj.Size,
			CreatedAt: obj.LastModified.UTC(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (r *rustfsStore) Get(ctx context.Context, key string) (ArtifactMeta, []byte, error) {
	if err := validateArtifactKey(key); err != nil {
		return ArtifactMeta{}, nil, err
	}
	obj, err := r.client.GetObject(ctx, r.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return ArtifactMeta{}, nil, err
	}
	defer obj.Close()

	info, err := obj.Stat()
	if err != nil {
		resp := minio.ToErrorResponse(err)
		if resp.Code == "NoSuchKey" || resp.StatusCode == http.StatusNotFound {
			return ArtifactMeta{}, nil, errArtifactNotFound
		}
		return ArtifactMeta{}, nil, err
	}
	data, err := io.ReadAll(io.LimitReader(obj, 10<<20))
	if err != nil {
		return ArtifactMeta{}, nil, err
	}
	return ArtifactMeta{
		Key:       info.Key,
		RunID:     info.UserMetadata["Run-Id"],
		Agent:     info.UserMetadata["Agent"],
		Topic:     info.UserMetadata["Topic"],
		SizeBytes: info.Size,
		CreatedAt: info.LastModified.UTC(),
	}, data, nil
}

func (s *Server) handleListArtifacts(w http.ResponseWriter, r *http.Request) {
	items, err := s.artifacts.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if items == nil {
		items = []ArtifactMeta{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleGetArtifact(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	meta, data, err := s.artifacts.Get(r.Context(), key)
	if err != nil {
		switch {
		case errors.Is(err, errInvalidArtifact):
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		case errors.Is(err, errArtifactNotFound):
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		default:
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		}
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("X-Artifact-Agent", meta.Agent)
	w.Header().Set("X-Artifact-Topic", meta.Topic)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (r *rustfsStore) Delete(ctx context.Context, key string) error {
	if err := validateArtifactKey(key); err != nil {
		return err
	}
	if _, err := r.client.StatObject(ctx, r.bucket, key, minio.StatObjectOptions{}); err != nil {
		resp := minio.ToErrorResponse(err)
		if resp.Code == "NoSuchKey" || resp.StatusCode == http.StatusNotFound {
			return errArtifactNotFound
		}
		return err
	}
	return r.client.RemoveObject(ctx, r.bucket, key, minio.RemoveObjectOptions{})
}

func (s *Server) handleDeleteArtifact(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if err := s.artifacts.Delete(r.Context(), key); err != nil {
		switch {
		case errors.Is(err, errInvalidArtifact):
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		case errors.Is(err, errArtifactNotFound):
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		default:
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
