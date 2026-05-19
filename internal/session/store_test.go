package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreCreateAppendLoad(t *testing.T) {
	store := NewStore(t.TempDir())
	record, err := store.Create("run", "test-model", "/tmp", "trace")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := store.Append(record.ID, Message{Role: "user", Content: "hello"}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}
	loaded, err := store.Load(record.ID)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(loaded.Messages) != 1 {
		t.Fatalf("len(Messages) = %d, want 1", len(loaded.Messages))
	}
}

func TestStoreForkCopiesMessages(t *testing.T) {
	store := NewStore(t.TempDir())
	record, err := store.Create("run", "test-model", "/tmp", "trace")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := store.Append(record.ID, Message{Role: "user", Content: "hello"}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}
	base, err := store.Load(record.ID)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	forked, err := store.Fork(base, "run", "test-model", "/tmp", "trace2")
	if err != nil {
		t.Fatalf("Fork() error = %v", err)
	}
	if forked.ParentID != base.ID {
		t.Fatalf("ParentID = %q, want %q", forked.ParentID, base.ID)
	}
	if len(forked.Messages) != 1 {
		t.Fatalf("len(Messages) = %d, want 1", len(forked.Messages))
	}
}

func TestStoreListUsesUpdatedSummary(t *testing.T) {
	store := NewStore(t.TempDir())
	record, err := store.Create("run", "test-model", "/tmp", "trace")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := store.Append(record.ID, Message{Role: "user", Content: "first"}); err != nil {
		t.Fatalf("Append() first error = %v", err)
	}
	if err := store.Append(record.ID, Message{Role: "assistant", Content: "second"}); err != nil {
		t.Fatalf("Append() second error = %v", err)
	}

	items, err := store.List(10)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("len(List()) = %d, want 1", len(items))
	}
	if items[0].LastText != "second" {
		t.Fatalf("LastText = %q, want %q", items[0].LastText, "second")
	}
}

func TestStoreListRecoversFromBrokenIndex(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	record, err := store.Create("run", "test-model", "/tmp", "trace")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := store.Append(record.ID, Message{Role: "user", Content: "hello"}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, "sessions.index.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	reloaded := NewStore(dir)
	items, err := reloaded.List(10)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("len(List()) = %d, want 1", len(items))
	}
	if items[0].ID != record.ID {
		t.Fatalf("ID = %q, want %q", items[0].ID, record.ID)
	}
}
