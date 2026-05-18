package session

import "testing"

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
