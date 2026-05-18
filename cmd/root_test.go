package cmd

import "testing"

func TestShowThinkingIsPersistentFlag(t *testing.T) {
	original := *rootState
	defer func() {
		*rootState = original
	}()

	cmd := newRootCmd()
	cmd.SetArgs([]string{"--show-thinking", "run", "--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !rootState.ShowTrace {
		t.Fatal("rootState.ShowTrace should be true when --show-thinking is used before subcommand")
	}
}
