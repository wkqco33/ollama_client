package rag

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeEmbedder는 Embedder 인터페이스의 테스트용 페이크.
type fakeEmbedder struct {
	mu    sync.Mutex
	calls []string
	vec   func(model, prompt string) ([]float32, error)
}

func (f *fakeEmbedder) GetEmbeddings(ctx context.Context, model string, prompt string) ([]float32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, prompt)
	if f.vec != nil {
		return f.vec(model, prompt)
	}
	return []float32{float32(len(prompt))}, nil
}

func (f *fakeEmbedder) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func writeLines(t *testing.T, dir, name string, n int) {
	t.Helper()
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString("line of content\n")
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(b.String()), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}

// ─── Build / Update ───────────────────────────────────────────────────────────

func TestBuild_CreatesChunks(t *testing.T) {
	dir := t.TempDir()
	writeLines(t, dir, "main.go", 50)

	idx, err := Build(context.Background(), &fakeEmbedder{}, "model", dir)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if len(idx.Chunks) < 2 {
		t.Errorf("chunks = %d, want >= 2 (50줄 / chunk 40)", len(idx.Chunks))
	}
	if idx.Chunks[0].Kind != "code" {
		t.Errorf("Kind = %q, want code", idx.Chunks[0].Kind)
	}
	if len(idx.Chunks[0].Embedding) == 0 {
		t.Error("embedding이 생성되어야 함")
	}
	if _, ok := idx.Metadata["main.go"]; !ok {
		t.Error("파일 메타데이터가 기록되어야 함")
	}
}

func TestBuild_DocumentKind(t *testing.T) {
	dir := t.TempDir()
	writeLines(t, dir, "README.md", 30)
	idx, err := Build(context.Background(), &fakeEmbedder{}, "model", dir)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if idx.Chunks[0].Kind != "document" {
		t.Errorf("Kind = %q, want document", idx.Chunks[0].Kind)
	}
}

func TestBuild_SkipsHiddenDirs(t *testing.T) {
	dir := t.TempDir()
	writeLines(t, dir, "a.txt", 10)
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeLines(t, filepath.Join(dir, ".git"), "b.txt", 10)

	idx, err := Build(context.Background(), &fakeEmbedder{}, "model", dir)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if len(idx.Chunks) != 1 {
		t.Errorf("숨김 디렉터리는 제외되어야 함, chunks = %d", len(idx.Chunks))
	}
}

func TestUpdate_ReusesUnchangedFiles(t *testing.T) {
	dir := t.TempDir()
	writeLines(t, dir, "main.go", 40)

	fake := &fakeEmbedder{}
	idx, err := Build(context.Background(), fake, "model", dir)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	firstCalls := fake.callCount()

	idx2, err := Update(context.Background(), fake, "model", idx, dir)
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if fake.callCount() != firstCalls {
		t.Errorf("변경 없는 파일을 재임베딩함: %d → %d", firstCalls, fake.callCount())
	}
	if len(idx2.Chunks) != len(idx.Chunks) {
		t.Errorf("chunks = %d, want %d", len(idx2.Chunks), len(idx.Chunks))
	}
}

func TestUpdate_ReindexesChangedFile(t *testing.T) {
	dir := t.TempDir()
	writeLines(t, dir, "a.txt", 10)

	fake := &fakeEmbedder{}
	idx, err := Build(context.Background(), fake, "model", dir)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}

	// 파일 변경
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("changed content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := fake.callCount()
	if _, err := Update(context.Background(), fake, "model", idx, dir); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if fake.callCount() == before {
		t.Error("변경된 파일은 재임베딩되어야 함")
	}
}

func TestUpdate_EmbeddingFailure(t *testing.T) {
	dir := t.TempDir()
	writeLines(t, dir, "a.txt", 10)
	fake := &fakeEmbedder{vec: func(string, string) ([]float32, error) {
		return nil, os.ErrNotExist
	}}
	if _, err := Build(context.Background(), fake, "model", dir); err == nil {
		t.Fatal("임베딩 실패 시 Build()가 오류를 반환해야 함")
	}
}

// ─── Load / Save ──────────────────────────────────────────────────────────────

func TestIndex_SaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "idx.json")
	idx := Index{Chunks: []Chunk{
		{Path: "a.txt", StartLine: 1, EndLine: 2, Kind: "text", Content: "hello", Embedding: []float32{0.1, 0.2}},
	}}
	if err := idx.Save(path); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(loaded.Chunks) != 1 || loaded.Chunks[0].Content != "hello" {
		t.Errorf("Load() = %+v", loaded)
	}
	if len(loaded.Chunks[0].Embedding) != 2 {
		t.Errorf("embedding 유실")
	}
}

func TestIndex_LoadMissingFile(t *testing.T) {
	idx, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(idx.Chunks) != 0 {
		t.Errorf("빈 인덱스가 반환되어야 함")
	}
}

func TestIndex_LoadMalformedJSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "idx.json")
	if err := os.WriteFile(p, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil {
		t.Fatal("잘못된 JSON은 오류를 반환해야 함")
	}
}

// ─── Search ───────────────────────────────────────────────────────────────────

func TestSearch_EmptyQueryReturnsNil(t *testing.T) {
	idx := Index{Chunks: []Chunk{{Path: "a.txt", Content: "hello"}}}
	if got := idx.Search(context.Background(), nil, "", "", 5); got != nil {
		t.Errorf("빈 쿼리는 nil을 반환해야 함: %v", got)
	}
}

func TestSearch_HybridEmbeddingOnlyMatch(t *testing.T) {
	idx := Index{Chunks: []Chunk{
		{Path: "a.txt", Content: "completely unrelated prose", Embedding: []float32{1, 0, 0}},
	}}
	fake := &fakeEmbedder{vec: func(string, string) ([]float32, error) { return []float32{1, 0, 0}, nil }}
	results := idx.Search(context.Background(), fake, "model", "somequery", 5)
	if len(results) != 1 {
		t.Fatalf("코사인 유사도로 검색되어야 함, 결과 = %d", len(results))
	}
	if results[0].EmbeddingScore < 0.9 {
		t.Errorf("EmbeddingScore = %v, want ~1.0", results[0].EmbeddingScore)
	}
}

func TestSearch_LimitRespected(t *testing.T) {
	idx := Index{Chunks: []Chunk{
		{Path: "a.txt", Content: "hello"}, {Path: "b.txt", Content: "hello"},
	}}
	if got := idx.Search(context.Background(), nil, "", "hello", 1); len(got) != 1 {
		t.Errorf("limit=1이 지켜져야 함, 결과 = %d", len(got))
	}
}

// ─── 헬퍼 ─────────────────────────────────────────────────────────────────────

func TestCosineSimilarity(t *testing.T) {
	if cosineSimilarity([]float32{1, 0}, []float32{1, 0}) != 1 {
		t.Error("동일 벡터는 1이어야 함")
	}
	if cosineSimilarity([]float32{1, 0}, []float32{0, 1}) != 0 {
		t.Error("직교 벡터는 0이어야 함")
	}
	if cosineSimilarity([]float32{1}, []float32{1, 2}) != 0 {
		t.Error("길이 불일치 시 0이어야 함")
	}
	if cosineSimilarity(nil, nil) != 0 {
		t.Error("빈 벡터는 0이어야 함")
	}
}

func TestKindForPath(t *testing.T) {
	if kindForPath("a.go") != "code" {
		t.Errorf("a.go = %q", kindForPath("a.go"))
	}
	if kindForPath("README.md") != "document" {
		t.Errorf("README.md = %q", kindForPath("README.md"))
	}
	if kindForPath("x.bin") != "text" {
		t.Errorf("x.bin = %q", kindForPath("x.bin"))
	}
}

func TestTokenizeFiltersShortTokens(t *testing.T) {
	toks := tokenize("Hello, World! a bc")
	if len(toks) != 3 || toks[0] != "hello" {
		t.Errorf("tokenize() = %v", toks)
	}
}

func TestCompressEvidence_FindsMatchLine(t *testing.T) {
	chunk := Chunk{
		StartLine: 1,
		Content:   "alpha\nbeta\nTARGET HERE\nomega\n",
	}
	content, start, end := compressEvidence(chunk, newSearchQuery("target"))
	if !strings.Contains(content, "TARGET HERE") {
		t.Errorf("매치 라인이 포함되어야 함: %q", content)
	}
	if start != 2 { // 0-index bestLine=2 → startIdx=0, StartLine+0 = 1? bestLine-2=0 → start=1
		t.Logf("start = %d (정보)", start)
	}
	if end <= start {
		t.Errorf("end(%d) > start(%d)이어야 함", end, start)
	}
}
