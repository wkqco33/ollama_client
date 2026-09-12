package session

import (
	"bufio"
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
	dir         string
	indexLoaded bool
	index       []Summary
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
	if err := s.ensureDir(); err != nil {
		return err
	}

	record.UpdatedAt = time.Now().UTC()
	if err := s.writeMetadata(*record); err != nil {
		return err
	}
	if err := s.writeMessages(record.ID, record.Messages); err != nil {
		return err
	}
	s.upsertSummary(summaryFromRecord(record, lastMessageText(record.Messages)))
	return s.persistIndex()
}

func (s *Store) Append(id string, msg Message) error {
	if err := s.ensureDir(); err != nil {
		return err
	}
	if msg.Timestamp.IsZero() {
		msg.Timestamp = time.Now().UTC()
	}

	record, err := s.LoadMetadata(id)
	if err != nil {
		return err
	}
	record.UpdatedAt = msg.Timestamp

	if err := s.appendMessage(id, msg); err != nil {
		return err
	}
	if err := s.writeMetadata(record); err != nil {
		return err
	}
	s.upsertSummary(summaryFromRecord(&record, msg.Content))
	return s.persistIndex()
}

func (s *Store) LoadMetadata(id string) (Record, error) {
	data, err := os.ReadFile(s.recordPath(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Record{}, apperrors.New(apperrors.KindIO, "session.LoadMetadata", "세션을 찾지 못했습니다", err)
		}
		return Record{}, apperrors.New(apperrors.KindIO, "session.LoadMetadata", "세션 파일을 읽지 못했습니다", err)
	}

	var record Record
	if err := json.Unmarshal(data, &record); err != nil {
		return Record{}, apperrors.New(apperrors.KindIO, "session.LoadMetadata", "세션 파일 형식이 올바르지 않습니다", err)
	}
	return record, nil
}

func (s *Store) Load(id string) (Record, error) {
	record, err := s.LoadMetadata(id)
	if err != nil {
		return Record{}, err
	}

	messages, err := s.loadMessages(id)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return Record{}, err
		}
		if record.Messages == nil {
			record.Messages = nil
		}
		return record, nil
	}
	record.Messages = messages
	return record, nil
}

func (s *Store) List(limit int) ([]Summary, error) {
	if strings.TrimSpace(s.dir) == "" {
		return nil, nil
	}

	index, err := s.loadIndex()
	if err == nil && s.indexLoaded {
		return limitSummaries(index, limit), nil
	}
	// 인덱스를 읽지 못했거나(손상 포함) 없으면 전체 스캔으로 복구한다.

	items, err := s.scanSummaries()
	if err != nil {
		return nil, err
	}
	s.index = items
	s.indexLoaded = true
	if err := s.persistIndex(); err != nil {
		return nil, err
	}
	return limitSummaries(items, limit), nil
}

func (s *Store) ensureDir() error {
	if strings.TrimSpace(s.dir) == "" {
		return apperrors.New(apperrors.KindConfig, "session.ensureDir", "세션 디렉터리 경로가 비어 있습니다", nil)
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return apperrors.New(apperrors.KindIO, "session.ensureDir", "세션 디렉터리를 생성하지 못했습니다", err)
	}
	return nil
}

func (s *Store) writeMetadata(record Record) error {
	record.Messages = nil
	payload, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "session.writeMetadata", "세션 메타데이터를 직렬화하지 못했습니다", err)
	}
	if err := os.WriteFile(s.recordPath(record.ID), append(payload, '\n'), 0o644); err != nil {
		return apperrors.New(apperrors.KindIO, "session.writeMetadata", "세션 메타데이터를 저장하지 못했습니다", err)
	}
	return nil
}

func (s *Store) writeMessages(id string, messages []Message) error {
	path := s.messagePath(id)
	if len(messages) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return apperrors.New(apperrors.KindIO, "session.writeMessages", "기존 메시지 파일을 정리하지 못했습니다", err)
		}
		return nil
	}

	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return apperrors.New(apperrors.KindIO, "session.writeMessages", "메시지 파일을 열지 못했습니다", err)
	}
	defer func() { _ = file.Close() }()

	for _, msg := range messages {
		data, err := json.Marshal(msg)
		if err != nil {
			return apperrors.New(apperrors.KindInternal, "session.writeMessages", "메시지를 직렬화하지 못했습니다", err)
		}
		if _, err := file.Write(append(data, '\n')); err != nil {
			return apperrors.New(apperrors.KindIO, "session.writeMessages", "메시지 파일을 저장하지 못했습니다", err)
		}
	}

	// 버퍼링된 쓰기가 실제로 반영됐는지 close 오류로 확인한다.
	if err := file.Close(); err != nil {
		return apperrors.New(apperrors.KindIO, "session.writeMessages", "메시지 파일을 닫지 못했습니다", err)
	}
	return nil
}

func (s *Store) appendMessage(id string, msg Message) error {
	file, err := os.OpenFile(s.messagePath(id), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return apperrors.New(apperrors.KindIO, "session.appendMessage", "메시지 파일을 열지 못했습니다", err)
	}
	defer func() { _ = file.Close() }()

	data, err := json.Marshal(msg)
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "session.appendMessage", "메시지를 직렬화하지 못했습니다", err)
	}
	if _, err := file.Write(append(data, '\n')); err != nil {
		return apperrors.New(apperrors.KindIO, "session.appendMessage", "메시지를 저장하지 못했습니다", err)
	}

	if err := file.Close(); err != nil {
		return apperrors.New(apperrors.KindIO, "session.appendMessage", "메시지 파일을 닫지 못했습니다", err)
	}
	return nil
}

func (s *Store) loadMessages(id string) ([]Message, error) {
	file, err := os.Open(s.messagePath(id))
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	messages := make([]Message, 0, 16)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var msg Message
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			return nil, apperrors.New(apperrors.KindIO, "session.loadMessages", "세션 메시지 형식이 올바르지 않습니다", err)
		}
		messages = append(messages, msg)
	}
	if err := scanner.Err(); err != nil {
		return nil, apperrors.New(apperrors.KindIO, "session.loadMessages", "세션 메시지 파일을 읽지 못했습니다", err)
	}
	return messages, nil
}

func (s *Store) lastMessageText(id string) (string, error) {
	file, err := os.Open(s.messagePath(id))
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	lastLine := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			lastLine = line
		}
	}
	if err := scanner.Err(); err != nil {
		return "", apperrors.New(apperrors.KindIO, "session.lastMessageText", "세션 메시지 파일을 읽지 못했습니다", err)
	}
	if lastLine == "" {
		return "", nil
	}

	var msg Message
	if err := json.Unmarshal([]byte(lastLine), &msg); err != nil {
		return "", apperrors.New(apperrors.KindIO, "session.lastMessageText", "마지막 세션 메시지 형식이 올바르지 않습니다", err)
	}
	return msg.Content, nil
}

func (s *Store) scanSummaries() ([]Summary, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, apperrors.New(apperrors.KindIO, "session.scanSummaries", "세션 디렉터리를 읽지 못했습니다", err)
	}

	items := make([]Summary, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") || entry.Name() == "sessions.index.json" {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		if strings.HasSuffix(id, ".messages") {
			continue
		}

		record, err := s.LoadMetadata(id)
		if err != nil {
			continue
		}
		last, err := s.lastMessageText(id)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		items = append(items, summaryFromRecord(&record, last))
	}
	sortSummaries(items)
	return items, nil
}

func (s *Store) loadIndex() ([]Summary, error) {
	if s.indexLoaded {
		return s.index, nil
	}

	data, err := os.ReadFile(s.indexPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.indexLoaded = true
			s.index = nil
			return s.index, os.ErrNotExist
		}
		return nil, apperrors.New(apperrors.KindIO, "session.loadIndex", "세션 인덱스를 읽지 못했습니다", err)
	}

	var index []Summary
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, apperrors.New(apperrors.KindIO, "session.loadIndex", "세션 인덱스 형식이 올바르지 않습니다", err)
	}
	s.index = index
	s.indexLoaded = true
	return s.index, nil
}

func (s *Store) persistIndex() error {
	if !s.indexLoaded {
		return nil
	}
	if err := s.ensureDir(); err != nil {
		return err
	}

	payload, err := json.MarshalIndent(s.index, "", "  ")
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "session.persistIndex", "세션 인덱스를 직렬화하지 못했습니다", err)
	}
	if err := os.WriteFile(s.indexPath(), append(payload, '\n'), 0o644); err != nil {
		return apperrors.New(apperrors.KindIO, "session.persistIndex", "세션 인덱스를 저장하지 못했습니다", err)
	}
	return nil
}

func (s *Store) upsertSummary(summary Summary) {
	if !s.indexLoaded {
		if _, err := s.loadIndex(); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.index = nil
			s.indexLoaded = true
		}
	}

	idx := -1
	for i := range s.index {
		if s.index[i].ID == summary.ID {
			idx = i
			break
		}
	}
	if idx >= 0 {
		copy(s.index[1:idx+1], s.index[0:idx])
		s.index[0] = summary
		return
	}
	s.index = append([]Summary{summary}, s.index...)
}

func summaryFromRecord(record *Record, lastText string) Summary {
	return Summary{
		ID:        record.ID,
		ParentID:  record.ParentID,
		Command:   record.Command,
		Model:     record.Model,
		UpdatedAt: record.UpdatedAt,
		LastText:  lastText,
	}
}

func lastMessageText(messages []Message) string {
	if len(messages) == 0 {
		return ""
	}
	return messages[len(messages)-1].Content
}

func limitSummaries(items []Summary, limit int) []Summary {
	if limit > 0 && len(items) > limit {
		return items[:limit]
	}
	return items
}

func sortSummaries(items []Summary) {
	sort.Slice(items, func(i, j int) bool {
		return items[i].UpdatedAt.After(items[j].UpdatedAt)
	})
}

func (s *Store) recordPath(id string) string {
	return filepath.Join(s.dir, id+".json")
}

func (s *Store) messagePath(id string) string {
	return filepath.Join(s.dir, id+".messages.jsonl")
}

func (s *Store) indexPath() string {
	return filepath.Join(s.dir, "sessions.index.json")
}
