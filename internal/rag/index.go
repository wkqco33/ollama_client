package rag

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"

	"ollama_client/internal/apperrors"
)

const defaultSearchCandidateLimit = 24

type Chunk struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Kind      string `json:"kind,omitempty"`
	Content   string `json:"content"`
}

type FileMetadata struct {
	ModTime int64  `json:"mod_time"`
	Size    int64  `json:"size"`
	Hash    string `json:"hash,omitempty"`
}

type Index struct {
	Chunks   []Chunk                 `json:"chunks"`
	Metadata map[string]FileMetadata `json:"metadata,omitempty"`
}

type Match struct {
	Path      string
	StartLine int
	EndLine   int
	Kind      string
	Content   string
	Score     int
}

func Build(root string) (Index, error) {
	return Update(Index{Metadata: make(map[string]FileMetadata)}, root)
}

func Update(idx Index, root string) (Index, error) {
	if idx.Metadata == nil {
		idx.Metadata = make(map[string]FileMetadata)
	}
	existingChunks := make(map[string][]Chunk, len(idx.Metadata))
	for i := range idx.Chunks {
		chunk := idx.Chunks[i]
		existingChunks[chunk.Path] = append(existingChunks[chunk.Path], chunk)
	}

	type task struct {
		rel  string
		path string
		info os.FileInfo
	}

	tasks := make(chan task, 128)
	g, ctx := errgroup.WithContext(context.Background())

	var mu sync.Mutex
	newChunks := make([]Chunk, 0, len(idx.Chunks))
	newMetadata := make(map[string]FileMetadata)

	// 워커 풀 시작
	numWorkers := runtime.NumCPU()
	for i := 0; i < numWorkers; i++ {
		g.Go(func() error {
			for t := range tasks {
				select {
				case <-ctx.Done():
					return ctx.Err()
				default:
				}

				mu.Lock()
				meta, exists := idx.Metadata[t.rel]
				mu.Unlock()

				var fileChunks []Chunk
				if exists && meta.ModTime == t.info.ModTime().Unix() && meta.Size == t.info.Size() {
					// 파일이 변경되지 않았으므로 기존 청크 유지
					fileChunks = append(fileChunks, existingChunks[t.rel]...)
				} else {
					// 파일이 변경되었거나 새로 추가됨
					data, err := os.ReadFile(t.path)
					if err != nil {
						continue
					}
					if !utf8.Valid(data) {
						continue
					}

					lines := strings.Split(string(data), "\n")
					chunkLines := chunkSizeForPath(t.path)
					for i := 0; i < len(lines); i += chunkLines {
						end := i + chunkLines
						if end > len(lines) {
							end = len(lines)
						}
						content := strings.Join(lines[i:end], "\n")
						content = strings.TrimSpace(content)
						if content == "" {
							continue
						}
						fileChunks = append(fileChunks, Chunk{
							Path:      t.rel,
							StartLine: i + 1,
							EndLine:   end,
							Kind:      kindForPath(t.path),
							Content:   content,
						})
					}
				}

				mu.Lock()
				newChunks = append(newChunks, fileChunks...)
				newMetadata[t.rel] = FileMetadata{
					ModTime: t.info.ModTime().Unix(),
					Size:    t.info.Size(),
				}
				mu.Unlock()
			}
			return nil
		})
	}

	// 디렉터리 스캔
	g.Go(func() error {
		defer close(tasks)
		return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			if strings.HasPrefix(name, ".") && path != root {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}

			rel, _ := filepath.Rel(root, path)
			info, err := d.Info()
			if err != nil {
				return nil
			}

			select {
			case tasks <- task{rel: rel, path: path, info: info}:
			case <-ctx.Done():
				return ctx.Err()
			}
			return nil
		})
	})

	if err := g.Wait(); err != nil {
		return Index{}, apperrors.New(apperrors.KindIO, "rag.Update", "RAG 인덱스를 업데이트하지 못했습니다", err)
	}

	idx.Chunks = newChunks
	idx.Metadata = newMetadata
	return idx, nil
}

func Load(path string) (Index, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Index{}, nil
		}
		return Index{}, apperrors.New(apperrors.KindIO, "rag.Load", "RAG 인덱스를 읽지 못했습니다", err)
	}
	var idx Index
	if err := json.Unmarshal(data, &idx); err != nil {
		return Index{}, apperrors.New(apperrors.KindIO, "rag.Load", "RAG 인덱스 형식이 올바르지 않습니다", err)
	}
	return idx, nil
}

func (idx Index) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return apperrors.New(apperrors.KindIO, "rag.Save", "RAG 디렉터리를 생성하지 못했습니다", err)
	}
	payload, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "rag.Save", "RAG 인덱스를 직렬화하지 못했습니다", err)
	}
	if err := os.WriteFile(path, append(payload, '\n'), 0o644); err != nil {
		return apperrors.New(apperrors.KindIO, "rag.Save", "RAG 인덱스를 저장하지 못했습니다", err)
	}
	return nil
}

func (idx Index) Search(query string, limit int) []Match {
	search := newSearchQuery(query)
	if len(search.tokens) == 0 || limit <= 0 {
		return nil
	}

	candidateLimit := limit
	if candidateLimit < defaultSearchCandidateLimit {
		candidateLimit = defaultSearchCandidateLimit
	}
	scored := make([]scoredChunk, 0, minInt(len(idx.Chunks), candidateLimit))
	for i := range idx.Chunks {
		chunk := idx.Chunks[i]
		score := scoreChunk(chunk, search)
		if score == 0 {
			continue
		}
		scored = append(scored, scoredChunk{chunk: chunk, score: score})
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score == scored[j].score {
			return scored[i].chunk.Path < scored[j].chunk.Path
		}
		return scored[i].score > scored[j].score
	})
	if len(scored) > limit {
		scored = scored[:limit]
	}

	matches := make([]Match, 0, len(scored))
	for i := range scored {
		chunk := scored[i].chunk
		content, start, end := compressEvidence(chunk, search)
		matches = append(matches, Match{
			Path:      chunk.Path,
			StartLine: start,
			EndLine:   end,
			Kind:      chunk.Kind,
			Content:   content,
			Score:     scored[i].score,
		})
	}
	return matches
}

type searchQuery struct {
	lower  string
	tokens []string
}

type scoredChunk struct {
	chunk Chunk
	score int
}

func newSearchQuery(query string) searchQuery {
	lower := strings.ToLower(query)
	return searchQuery{
		lower:  lower,
		tokens: tokenizeLower(lower),
	}
}

func scoreChunk(chunk Chunk, search searchQuery) int {
	text := strings.ToLower(chunk.Content)
	path := strings.ToLower(chunk.Path)
	score := 0

	// 전체 쿼리 일치 (가장 높은 가중치)
	if strings.Contains(text, search.lower) {
		score += 10
	}
	if strings.Contains(path, search.lower) {
		score += 15
	}

	// 개별 토큰 일치
	for _, token := range search.tokens {
		if !strings.Contains(text, token) && !strings.Contains(path, token) {
			continue
		}
		count := strings.Count(text, token)
		if count > 5 {
			count = 5 // 개별 토큰 과다 반복 점수 제한
		}
		score += count

		if strings.Contains(path, token) {
			score += 5
		}
	}

	// 가중치 보정: 파일 타입 및 중요도
	if chunk.Kind == "document" {
		if strings.Contains(path, "readme") || strings.Contains(path, "guide") {
			score += 5
		}
	} else if chunk.Kind == "code" {
		// 코드는 정의부나 중요 키워드가 포함될 가능성이 높으므로 약간의 보너스
		score += 2
	}
	return score
}

func tokenize(query string) []string {
	return tokenizeLower(strings.ToLower(query))
}

func tokenizeLower(lower string) []string {
	raw := strings.Fields(lower)
	out := make([]string, 0, len(raw))
	for _, token := range raw {
		token = strings.Trim(token, " \t\r\n.,:;!?()[]{}<>\"'")
		if len(token) < 2 {
			continue
		}
		out = append(out, token)
	}
	return out
}

func kindForPath(path string) string {
	switch filepath.Ext(path) {
	case ".md", ".txt", ".rst":
		return "document"
	case ".go", ".py", ".js", ".ts", ".java", ".c", ".cc", ".cpp", ".h", ".hpp":
		return "code"
	default:
		return "text"
	}
}

func chunkSizeForPath(path string) int {
	switch kindForPath(path) {
	case "document":
		return 20
	case "code":
		return 40
	default:
		return 30
	}
}

func compressEvidence(chunk Chunk, search searchQuery) (string, int, int) {
	lines := strings.Split(chunk.Content, "\n")
	bestLine := -1
	bestScore := 0
	for i, line := range lines {
		lower := strings.ToLower(line)
		score := 0
		if strings.Contains(lower, search.lower) {
			score += 4
		}
		for _, token := range search.tokens {
			if !strings.Contains(lower, token) {
				continue
			}
			score += strings.Count(lower, token)
		}
		if score > bestScore {
			bestScore = score
			bestLine = i
		}
	}
	if bestLine < 0 {
		if len(lines) > 10 {
			lines = lines[:10]
		}
		return strings.Join(lines, "\n"), chunk.StartLine, minInt(chunk.EndLine, chunk.StartLine+len(lines)-1)
	}
	startIdx := maxInt(0, bestLine-2)
	endIdx := minInt(len(lines), bestLine+3)
	return strings.Join(lines[startIdx:endIdx], "\n"), chunk.StartLine + startIdx, chunk.StartLine + endIdx - 1
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
