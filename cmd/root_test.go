package cmd

import "testing"

func TestShowThinkingIsPersistentFlag(t *testing.T) {
	original := *rootState
	defer func() {
		*rootState = original
	}()

	cmd := newRootCmd()

	// --show-thinking가 persistent 플래그로 등록되어 있어야 한다.
	var found bool
	for _, f := range cmd.PersistentFlags().All() {
		if f.Name == "show-thinking" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("--show-thinking is not registered as a persistent flag")
	}

	// 하위 커맨드 앞에 와도 파싱되어 rootState에 바인딩되어야 한다.
	if _, err := cmd.PersistentFlags().Parse([]string{"--show-thinking"}); err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if !rootState.ShowTrace {
		t.Fatal("rootState.ShowTrace should be true when --show-thinking is parsed")
	}
}
