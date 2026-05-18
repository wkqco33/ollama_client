package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ollama_client/internal/apperrors"
)

type Message struct {
	Role      string         `json:"role"`
	Name      string         `json:"name,omitempty"`
	Content   string         `json:"content"`
	Meta      map[string]any `json:"meta,omitempty"`
	Timestamp time.Time      `json:"timestamp"`
}

type Record struct {
	ID        string    `json:"id"`
	ParentID  string    `json:"parent_id,omitempty"`
	Command   string    `json:"command"`
	Model     string    `json:"model"`
	WorkDir   string    `json:"work_dir"`
	TraceID   string    `json:"trace_id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Messages  []Message `json:"messages"`
}

type Summary struct {
	ID        string    `json:"id"`
	ParentID  string    `json:"parent_id,omitempty"`
	Command   string    `json:"command"`
	Model     string    `json:"model"`
	UpdatedAt time.Time `json:"updated_at"`
	LastText  string    `json:"last_text"`
}

type Store struct {
	dir string
}

func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

func NewID() string {
	return time.Now().UTC().Format("20060102T150405.000000000")
}

func (s *Store) Create(command, model, workDir, traceID string) (*Record, error) {
	record := &Record{
		ID:        NewID(),
		Command:   command,
		Model:     model,
		WorkDir:   workDir,
		TraceID:   traceID,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	if err := s.Save(record); err != nil {
		return nil, err
	}
	return record, nil
}

func (s *Store) Fork(base Record, command, model, workDir, traceID string) (*Record, error) {
	forked := &Record{
		ID:        NewID(),
		ParentID:  base.ID,
		Command:   command,
		Model:     model,
		WorkDir:   workDir,
		TraceID:   traceID,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
		Messages:  append([]Message(nil), base.Messages...),
	}
	if err := s.Save(forked); err != nil {
		return nil, err
	}
	return forked, nil
}

func (s *Store) Save(record *Record) error {
	if strings.TrimSpace(s.dir) == "" {
		return apperrors.New(apperrors.KindConfig, "session.Save", "세션 디렉터리 경로가 비어 있습니다", nil)
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return apperrors.New(apperrors.KindIO, "session.Save", "세션 디렉터리를 생성하지 못했습니다", err)
	}
	record.UpdatedAt = time.Now().UTC()
	payload, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "session.Save", "세션을 직렬화하지 못했습니다", err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, record.ID+".json"), append(payload, '\n'), 0o644); err != nil {
		return apperrors.New(apperrors.KindIO, "session.Save", "세션 파일을 저장하지 못했습니다", err)
	}
	return nil
}

func (s *Store) Append(id string, msg Message) error {
	record, err := s.Load(id)
	if err != nil {
		return err
	}
	if msg.Timestamp.IsZero() {
		msg.Timestamp = time.Now().UTC()
	}
	record.Messages = append(record.Messages, msg)
	return s.Save(&record)
}

func (s *Store) Load(id string) (Record, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, id+".json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Record{}, apperrors.New(apperrors.KindIO, "session.Load", "세션을 찾지 못했습니다", err)
		}
		return Record{}, apperrors.New(apperrors.KindIO, "session.Load", "세션 파일을 읽지 못했습니다", err)
	}
	var record Record
	if err := json.Unmarshal(data, &record); err != nil {
		return Record{}, apperrors.New(apperrors.KindIO, "session.Load", "세션 파일 형식이 올바르지 않습니다", err)
	}
	return record, nil
}

func (s *Store) List(limit int) ([]Summary, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, apperrors.New(apperrors.KindIO, "session.List", "세션 디렉터리를 읽지 못했습니다", err)
	}

	items := make([]Summary, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		record, err := s.Load(id)
		if err != nil {
			continue
		}
		last := ""
		if n := len(record.Messages); n > 0 {
			last = record.Messages[n-1].Content
		}
		items = append(items, Summary{
			ID:        record.ID,
			ParentID:  record.ParentID,
			Command:   record.Command,
			Model:     record.Model,
			UpdatedAt: record.UpdatedAt,
			LastText:  last,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].UpdatedAt.After(items[j].UpdatedAt)
	})
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}
