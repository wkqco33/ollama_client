package tools

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ollama_client/internal/config"
)

func testInvocation(workDir string, rawArgs map[string]any) Invocation {
	return Invocation{
		RawArgs: rawArgs,
		Config:  config.Default(),
		WorkDir: workDir,
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// ─── FileWriteTool ────────────────────────────────────────────────────────────

func TestFileWriteToolWritesFile(t *testing.T) {
	dir := t.TempDir()
	res, err := (FileWriteTool{}).Call(context.Background(), testInvocation(dir, map[string]any{
		"path": "sub/out.txt", "content": "hello",
	}))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "sub", "out.txt"))
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if string(data) != "hello" {
		t.Errorf("파일 내용 = %q, want hello", string(data))
	}
	if res.Meta["bytes"] != 5 {
		t.Errorf("bytes = %v, want 5", res.Meta["bytes"])
	}
}

func TestFileWriteToolEmptyPath(t *testing.T) {
	_, err := (FileWriteTool{}).Call(context.Background(), testInvocation(t.TempDir(), map[string]any{"content": "x"}))
	if err == nil {
		t.Fatal("path가 비어 있으면 오류를 반환해야 함")
	}
}

func TestFileWriteToolOutsideWorkDir(t *testing.T) {
	_, err := (FileWriteTool{}).Call(context.Background(), testInvocation(t.TempDir(), map[string]any{
		"path": "../escape.txt", "content": "x",
	}))
	if err == nil {
		t.Fatal("작업 디렉터리 밖 경로는 오류를 반환해야 함")
	}
}

// ─── FileEditTool ─────────────────────────────────────────────────────────────

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}

func TestFileEditToolReplacesOnce(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "foo bar")
	res, err := (FileEditTool{}).Call(context.Background(), testInvocation(dir, map[string]any{
		"path": "a.txt", "old_string": "foo", "new_string": "bar",
	}))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(data) != "bar bar" {
		t.Errorf("수정 결과 = %q, want bar bar", string(data))
	}
	if res.Meta["replaced"] != 1 {
		t.Errorf("replaced = %v, want 1", res.Meta["replaced"])
	}
}

func TestFileEditToolReplaceAll(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "foo foo")
	if _, err := (FileEditTool{}).Call(context.Background(), testInvocation(dir, map[string]any{
		"path": "a.txt", "old_string": "foo", "new_string": "bar", "replace_all": true,
	})); err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(data) != "bar bar" {
		t.Errorf("수정 결과 = %q, want bar bar", string(data))
	}
}

func TestFileEditToolNoMatch(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "hello")
	if _, err := (FileEditTool{}).Call(context.Background(), testInvocation(dir, map[string]any{
		"path": "a.txt", "old_string": "xyz", "new_string": "q",
	})); err == nil {
		t.Fatal("일치하는 텍스트가 없으면 오류를 반환해야 함")
	}
}

func TestFileEditToolMultipleMatchRequiresReplaceAll(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.txt", "foo foo")
	if _, err := (FileEditTool{}).Call(context.Background(), testInvocation(dir, map[string]any{
		"path": "a.txt", "old_string": "foo", "new_string": "bar",
	})); err == nil {
		t.Fatal("여러 일치 시 replace_all 없으면 오류를 반환해야 함")
	}
}

// ─── FileFindTool ─────────────────────────────────────────────────────────────

func TestFileFindToolFindsByPattern(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "a.go", "x")
	writeFile(t, dir, "b.txt", "x")
	res, err := (FileFindTool{}).Call(context.Background(), testInvocation(dir, map[string]any{"pattern": "*.go"}))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if res.Content != "a.go" {
		t.Errorf("Content = %q, want a.go", res.Content)
	}
}

func TestFileFindToolEmptyPattern(t *testing.T) {
	_, err := (FileFindTool{}).Call(context.Background(), testInvocation(t.TempDir(), map[string]any{}))
	if err == nil {
		t.Fatal("pattern이 비어 있으면 오류를 반환해야 함")
	}
}

func TestFileFindToolNoMatch(t *testing.T) {
	res, err := (FileFindTool{}).Call(context.Background(), testInvocation(t.TempDir(), map[string]any{"pattern": "*.xyz"}))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if res.Content != "일치하는 파일이 없습니다." {
		t.Errorf("Content = %q", res.Content)
	}
}

// ─── ShellRunTool ─────────────────────────────────────────────────────────────

func TestShellRunToolExecutes(t *testing.T) {
	res, err := (ShellRunTool{}).Call(context.Background(), testInvocation(t.TempDir(), map[string]any{"command": "echo hello"}))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if strings.TrimSpace(res.Content) != "hello" {
		t.Errorf("Content = %q, want hello", res.Content)
	}
}

func TestShellRunToolDangerousCommand(t *testing.T) {
	if _, err := (ShellRunTool{}).Call(context.Background(), testInvocation(t.TempDir(), map[string]any{"command": "rm -rf /"})); err == nil {
		t.Fatal("위험한 명령은 오류를 반환해야 함")
	}
}

func TestShellRunToolEmptyCommand(t *testing.T) {
	if _, err := (ShellRunTool{}).Call(context.Background(), testInvocation(t.TempDir(), map[string]any{})); err == nil {
		t.Fatal("빈 명령은 오류를 반환해야 함")
	}
}

func TestShellRunToolDisabled(t *testing.T) {
	inv := testInvocation(t.TempDir(), map[string]any{"command": "echo hi"})
	inv.Config.ShellEnabled = false
	if _, err := (ShellRunTool{}).Call(context.Background(), inv); err == nil {
		t.Fatal("shell 비활성화 시 오류를 반환해야 함")
	}
}

func TestShellRunToolPolicyConfirm(t *testing.T) {
	inv := testInvocation(t.TempDir(), map[string]any{"command": "echo hi"})
	inv.Config.ShellPolicy = "confirm"
	if _, err := (ShellRunTool{}).Call(context.Background(), inv); err == nil {
		t.Fatal("confirm 정책 시 오류를 반환해야 함")
	}
}

// ─── HTTPFetchTool ────────────────────────────────────────────────────────────

func TestHTTPFetchToolFetches(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "body content")
	}))
	defer srv.Close()

	res, err := (HTTPFetchTool{}).Call(context.Background(), testInvocation(t.TempDir(), map[string]any{"url": srv.URL}))
	if err != nil {
		t.Fatalf("Call() error = %v", err)
	}
	if res.Content != "body content" {
		t.Errorf("Content = %q, want body content", res.Content)
	}
	if res.Meta["status_code"] != 200 {
		t.Errorf("status_code = %v, want 200", res.Meta["status_code"])
	}
}

func TestHTTPFetchToolNonHTTPURL(t *testing.T) {
	if _, err := (HTTPFetchTool{}).Call(context.Background(), testInvocation(t.TempDir(), map[string]any{"url": "file:///etc/passwd"})); err == nil {
		t.Fatal("http/https 외 URL은 오류를 반환해야 함")
	}
}

func TestHTTPFetchToolHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, "boom")
	}))
	defer srv.Close()

	if _, err := (HTTPFetchTool{}).Call(context.Background(), testInvocation(t.TempDir(), map[string]any{"url": srv.URL})); err == nil {
		t.Fatal("HTTP 오류 상태는 오류를 반환해야 함")
	}
}

// ─── Registry ─────────────────────────────────────────────────────────────────

func TestRegistryRunUnregistered(t *testing.T) {
	r := NewRegistry()
	if _, err := r.Run(context.Background(), "nope", Invocation{Config: config.Default()}); err == nil {
		t.Fatal("등록되지 않은 도구는 오류를 반환해야 함")
	}
}

func TestRegistrySpecsSorted(t *testing.T) {
	r := NewRegistry(FileWriteTool{}, FileReadTool{})
	specs := r.Specs()
	if len(specs) != 2 {
		t.Fatalf("Specs() 길이 = %d, want 2", len(specs))
	}
	if specs[0].Name != "file_read" || specs[1].Name != "file_write" {
		t.Errorf("Specs 정렬 오류: %v, %v", specs[0].Name, specs[1].Name)
	}
}

// ─── 헬퍼 ─────────────────────────────────────────────────────────────────────

func TestDecodeArgs(t *testing.T) {
	var out struct {
		Path  string `json:"path"`
		Count int    `json:"count"`
	}
	if err := DecodeArgs(map[string]any{"path": "x", "count": 3}, &out); err != nil {
		t.Fatalf("DecodeArgs() error = %v", err)
	}
	if out.Path != "x" || out.Count != 3 {
		t.Errorf("DecodeArgs() = %+v, want {x 3}", out)
	}
}

func TestResolvePath(t *testing.T) {
	dir := t.TempDir()
	got, err := resolvePath(dir, "a/b.txt")
	if err != nil {
		t.Fatalf("resolvePath() error = %v", err)
	}
	if got != filepath.Join(dir, "a", "b.txt") {
		t.Errorf("resolvePath() = %q", got)
	}
	if _, err := resolvePath(dir, "../escape"); err == nil {
		t.Fatal("작업 디렉터리 밖 경로는 오류를 반환해야 함")
	}
}

func TestValidateShellCommandAcceptsSafe(t *testing.T) {
	if err := validateShellCommand("echo hi"); err != nil {
		t.Errorf("안전한 명령이 차단됨: %v", err)
	}
}

func TestAddLineNumbers(t *testing.T) {
	got := addLineNumbers(true, []string{"a", "b"}, 1)
	if got != "1\ta\n2\tb" {
		t.Errorf("addLineNumbers() = %q", got)
	}
	if addLineNumbers(false, []string{"a"}, 1) != "a" {
		t.Errorf("비활성 시 원문을 반환해야 함")
	}
}

func TestIntValue(t *testing.T) {
	cases := []struct {
		in   any
		want int
	}{
		{3, 3}, {int64(3), 3}, {3.9, 3}, {"5", 5}, {"x", 0}, {nil, 0},
	}
	for _, c := range cases {
		if got := intValue(c.in); got != c.want {
			t.Errorf("intValue(%v) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestNormalizeToolName(t *testing.T) {
	if normalizeToolName("file_read") != "fileread" {
		t.Errorf("normalizeToolName(file_read) = %q", normalizeToolName("file_read"))
	}
	if normalizeToolName("FileRead") != "fileread" {
		t.Errorf("normalizeToolName(FileRead) = %q", normalizeToolName("FileRead"))
	}
}

func TestFirstNonEmpty(t *testing.T) {
	if firstNonEmpty("", "  ", "b") != "b" {
		t.Error("firstNonEmpty()가 첫 비어있지 않은 값을 반환해야 함")
	}
	if firstNonEmpty("", "") != "" {
		t.Error("firstNonEmpty()가 빈 문자열을 반환해야 함")
	}
}

func TestEnforcePolicyConfirmAndDeny(t *testing.T) {
	if err := enforcePolicy("shell", "allow"); err != nil {
		t.Errorf("allow 정책이 오류를 반환함: %v", err)
	}
	if err := enforcePolicy("shell", "confirm"); err == nil {
		t.Error("confirm 정책은 오류를 반환해야 함")
	}
	if err := enforcePolicy("http", "deny"); err == nil {
		t.Error("deny 정책은 오류를 반환해야 함")
	}
}
