package config

import (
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
