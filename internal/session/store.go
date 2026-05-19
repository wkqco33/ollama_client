package session

import (
	"encoding/json"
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

	// 메시지를 제외한 메타데이터 저장
	messages := record.Messages
	record.Messages = nil // 잠시 비움
	payload, err := json.MarshalIndent(record, "", "  ")
	record.Messages = messages // 복구
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "session.Save", "세션을 직렬화하지 못했습니다", err)
	}
	if err := os.WriteFile(filepath.Join(s.dir, record.ID+".json"), append(payload, '\n'), 0o644); err != nil {
		return apperrors.New(apperrors.KindIO, "session.Save", "세션 파일을 저장하지 못했습니다", err)
	}

	// 메시지를 JSONL 형식으로 저장
	if len(messages) > 0 {
		msgFile, err := os.OpenFile(filepath.Join(s.dir, record.ID+".messages.jsonl"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			return apperrors.New(apperrors.KindIO, "session.Save", "메시지 파일을 열지 못했습니다", err)
		}
		defer msgFile.Close()
		for _, msg := range messages {
			data, _ := json.Marshal(msg)
			msgFile.Write(append(data, '\n'))
		}
	}

	// 인덱스 업데이트
	return s.updateIndex(record, messages)
}

func (s *Store) Append(id string, msg Message) error {
	if msg.Timestamp.IsZero() {
		msg.Timestamp = time.Now().UTC()
	}

	// 1. 메타데이터 업데이트 (UpdatedAt만 갱신)
	record, err := s.LoadMetadata(id)
	if err != nil {
		return err
	}
	record.UpdatedAt = time.Now().UTC()
	
	// 2. 메시지 파일에 추가 (O(1))
	msgFile, err := os.OpenFile(filepath.Join(s.dir, id+".messages.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return apperrors.New(apperrors.KindIO, "session.Append", "메시지 파일을 열지 못했습니다", err)
	}
	defer msgFile.Close()
	data, _ := json.Marshal(msg)
	if _, err := msgFile.Write(append(data, '\n')); err != nil {
		return apperrors.New(apperrors.KindIO, "session.Append", "메시지를 저장하지 못했습니다", err)
	}

	// 3. 메타데이터 파일 저장 (메시지 없이)
	record.Messages = nil
	payload, _ := json.MarshalIndent(record, "", "  ")
	_ = os.WriteFile(filepath.Join(s.dir, id+".json"), append(payload, '\n'), 0o644)

	// 4. 인덱스 업데이트 (마지막 메시지 포함)
	return s.updateIndex(&record, []Message{msg})
}

func (s *Store) LoadMetadata(id string) (Record, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, id+".json"))
	if err != nil {
		return Record{}, apperrors.New(apperrors.KindIO, "session.Load", "세션을 찾지 못했습니다", err)
	}
	var record Record
	if err := json.Unmarshal(data, &record); err != nil {
		return Record{}, apperrors.New(apperrors.KindIO, "session.Load", "세션 파일 형식이 올바르지 않습니다", err)
	}
	return record, nil
}

func (s *Store) Load(id string) (Record, error) {
	record, err := s.LoadMetadata(id)
	if err != nil {
		return Record{}, err
	}

	// JSONL 메시지 로드
	msgPath := filepath.Join(s.dir, id+".messages.jsonl")
	data, err := os.ReadFile(msgPath)
	if err == nil {
		lines := strings.Split(string(data), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var msg Message
			if err := json.Unmarshal([]byte(line), &msg); err == nil {
				record.Messages = append(record.Messages, msg)
			}
		}
	} else if record.Messages == nil {
		// 레거시 지원: 기존 .json 파일에 메시지가 포함되어 있을 수도 있음
		// (단, LoadMetadata에서 json.Unmarshal 시 record.Messages가 채워졌을 것)
	}

	return record, nil
}

func (s *Store) List(limit int) ([]Summary, error) {
	// 인덱스 파일 로드 시도
	indexPath := filepath.Join(s.dir, "sessions.index.json")
	data, err := os.ReadFile(indexPath)
	if err == nil {
		var index []Summary
		if err := json.Unmarshal(data, &index); err == nil {
			if limit > 0 && len(index) > limit {
				return index[:limit], nil
			}
			return index, nil
		}
	}

	// 인덱스가 없으면 전체 스캔 (최초 1회 또는 복구용)
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, nil
	}

	items := make([]Summary, 0)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || entry.Name() == "sessions.index.json" {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		if strings.HasSuffix(id, ".messages") {
			continue
		}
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

	// 인덱스 파일 생성
	idxData, _ := json.MarshalIndent(items, "", "  ")
	_ = os.WriteFile(indexPath, append(idxData, '\n'), 0o644)

	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

func (s *Store) updateIndex(record *Record, messages []Message) error {
	indexPath := filepath.Join(s.dir, "sessions.index.json")
	var index []Summary
	data, err := os.ReadFile(indexPath)
	if err == nil {
		_ = json.Unmarshal(data, &index)
	}

	lastText := ""
	if len(messages) > 0 {
		lastText = messages[len(messages)-1].Content
	} else if len(record.Messages) > 0 {
		lastText = record.Messages[len(record.Messages)-1].Content
	}

	newSummary := Summary{
		ID:        record.ID,
		ParentID:  record.ParentID,
		Command:   record.Command,
		Model:     record.Model,
		UpdatedAt: record.UpdatedAt,
		LastText:  lastText,
	}

	found := false
	for i, item := range index {
		if item.ID == record.ID {
			index[i] = newSummary
			found = true
			break
		}
	}
	if !found {
		index = append(index, newSummary)
	}

	sort.Slice(index, func(i, j int) bool {
		return index[i].UpdatedAt.After(index[j].UpdatedAt)
	})

	idxData, _ := json.MarshalIndent(index, "", "  ")
	return os.WriteFile(indexPath, append(idxData, '\n'), 0o644)
}

