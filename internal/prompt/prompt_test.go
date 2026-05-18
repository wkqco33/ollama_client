package prompt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ollama_client/internal/config"
)

func TestLoadOverridesFromFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "default.chat_system.txt"), []byte("chat override"), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	set := Load(config.Config{
		PromptTemplateDir: dir,
		PromptProfile:     "default",
	})
	if !strings.Contains(set.ChatSystem, "override") {
		t.Fatalf("ChatSystem = %q, want override", set.ChatSystem)
	}
}
