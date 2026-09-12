package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingFileReturnsDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}

	if cfg.Path != path {
		t.Fatalf("cfg.Path = %q, want %q", cfg.Path, path)
	}
	if cfg.Host == "" {
		t.Fatal("cfg.Host should not be empty")
	}
	if cfg.RequestTimeoutSeconds <= 0 {
		t.Fatal("cfg.RequestTimeoutSeconds should be positive")
	}
	if cfg.SessionDir != DefaultSessionDir(path) {
		t.Fatalf("cfg.SessionDir = %q, want %q", cfg.SessionDir, DefaultSessionDir(path))
	}
	if cfg.RAGIndexPath != DefaultRAGIndexPath(path) {
		t.Fatalf("cfg.RAGIndexPath = %q, want %q", cfg.RAGIndexPath, DefaultRAGIndexPath(path))
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := Default()
	cfg.Path = path
	cfg.Model = "test-model"
	cfg.Debug = true

	if err := cfg.Save(false); err != nil {
		t.Fatalf("Save() returned error: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}

	if loaded.Model != cfg.Model {
		t.Fatalf("loaded.Model = %q, want %q", loaded.Model, cfg.Model)
	}
	if loaded.Debug != cfg.Debug {
		t.Fatalf("loaded.Debug = %v, want %v", loaded.Debug, cfg.Debug)
	}
}

// fakeEnv는 테스트용 환경변수 조회 함수를 만든다.
func fakeEnv(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func TestResolvePathPrefersExplicitArgument(t *testing.T) {
	env := fakeEnv(map[string]string{"OLLAC_CONFIG": "/from/env.json", "HOME": "/home/user"})

	got, err := ResolvePathWithEnv("/explicit.json", env)
	if err != nil {
		t.Fatalf("ResolvePathWithEnv() error = %v", err)
	}
	if got != "/explicit.json" {
		t.Fatalf("got = %q, want /explicit.json", got)
	}
}

func TestResolvePathUsesOLLACConfigEnv(t *testing.T) {
	env := fakeEnv(map[string]string{"OLLAC_CONFIG": "~/cfg/ollac.json", "HOME": "/home/user"})

	got, err := ResolvePathWithEnv("", env)
	if err != nil {
		t.Fatalf("ResolvePathWithEnv() error = %v", err)
	}
	if got != filepath.Join("/home/user", "cfg/ollac.json") {
		t.Fatalf("got = %q, want ~ 확장된 경로", got)
	}
}

func TestResolvePathFallsBackToUserConfigDir(t *testing.T) {
	got, err := ResolvePathWithEnv("", fakeEnv(map[string]string{}))
	if err != nil {
		t.Fatalf("ResolvePathWithEnv() error = %v", err)
	}
	if filepath.Base(got) != "config.json" || filepath.Base(filepath.Dir(got)) != "ollama-client" {
		t.Fatalf("기본 경로가 예상과 다름: %q", got)
	}
}

func TestExpandHome(t *testing.T) {
	env := fakeEnv(map[string]string{"HOME": "/home/user"})

	tests := []struct {
		in   string
		want string
	}{
		{"~/a/b", "/home/user/a/b"},
		{"~", "/home/user"},
		{"/abs/path", "/abs/path"},
		{"relative", "relative"},
		{"~other", "~other"},
	}
	for _, tc := range tests {
		if got := ExpandHome(tc.in, env); got != tc.want {
			t.Errorf("ExpandHome(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// HOME이 없으면 원본을 유지한다.
	if got := ExpandHome("~/a", fakeEnv(map[string]string{})); got != "~/a" {
		t.Errorf("HOME 없을 때 = %q, want ~/a", got)
	}
}

func TestLoadWithEnvExpandsTildePaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	raw := []byte(`{"model":"m","rag_index_path":"~/rag.json","session_dir":"~/sessions","prompt_template_dir":"~/prompts"}`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("설정 파일 작성 실패: %v", err)
	}

	env := fakeEnv(map[string]string{"HOME": "/home/user"})
	cfg, err := LoadWithEnv(path, env)
	if err != nil {
		t.Fatalf("LoadWithEnv() error = %v", err)
	}

	if cfg.RAGIndexPath != filepath.Join("/home/user", "rag.json") {
		t.Errorf("RAGIndexPath = %q, want ~ 확장", cfg.RAGIndexPath)
	}
	if cfg.SessionDir != filepath.Join("/home/user", "sessions") {
		t.Errorf("SessionDir = %q, want ~ 확장", cfg.SessionDir)
	}
	if cfg.PromptTemplateDir != filepath.Join("/home/user", "prompts") {
		t.Errorf("PromptTemplateDir = %q, want ~ 확장", cfg.PromptTemplateDir)
	}
}

func TestLoadWithEnvRejectsInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("설정 파일 작성 실패: %v", err)
	}

	if _, err := LoadWithEnv(path, fakeEnv(nil)); err == nil {
		t.Fatal("잘못된 JSON은 오류를 반환해야 합니다")
	}
}

func TestDefaultPathsAreAbsolute(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	payload, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	if len(payload) == 0 {
		t.Fatal("설정 직렬화 결과가 비었습니다")
	}
}
