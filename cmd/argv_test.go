package cmd

import (
	"reflect"
	"testing"
)

func TestNormalizeArgs_MovesGlobalFlagsAfterSubcommand(t *testing.T) {
	globals := map[string]bool{
		"config": true, "model": true, "debug": false, "yes": false, "y": false, "q": false,
	}

	tests := []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "값 있는 전역 플래그",
			args: []string{"--model", "llama3.2", "chat", "hi"},
			want: []string{"chat", "hi", "--model", "llama3.2"},
		},
		{
			name: "bool 전역 플래그",
			args: []string{"--yes", "clean"},
			want: []string{"clean", "--yes"},
		},
		{
			name: "단축 플래그",
			args: []string{"-y", "clean"},
			want: []string{"clean", "-y"},
		},
		{
			name: "인라인 값",
			args: []string{"--model=llama3.2", "chat"},
			want: []string{"chat", "--model=llama3.2"},
		},
		{
			name: "여러 전역 플래그 순서 유지",
			args: []string{"--debug", "--model", "m", "run", "p"},
			want: []string{"run", "p", "--debug", "--model", "m"},
		},
		{
			name: "서브커맨드 뒤 플래그는 그대로",
			args: []string{"chat", "--model", "m"},
			want: []string{"chat", "--model", "m"},
		},
		{
			name: "커맨드가 없으면 손대지 않음",
			args: []string{"--debug"},
			want: []string{"--debug"},
		},
		{
			name: "전역이 아닌 플래그는 앞에 유지",
			args: []string{"--unknown", "chat"},
			want: []string{"--unknown", "chat"},
		},
		{
			name: "빈 인자",
			args: nil,
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeArgs(tc.args, globals); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("normalizeArgs(%v) = %v, want %v", tc.args, got, tc.want)
			}
		})
	}
}

func TestFlagTokenName(t *testing.T) {
	tests := []struct {
		arg        string
		wantName   string
		wantInline bool
	}{
		{"--model", "model", false},
		{"--model=x", "model", true},
		{"-m", "m", false},
		{"-m=x", "m", true},
		{"--", "", false},
	}

	for _, tc := range tests {
		name, inline := flagTokenName(tc.arg)
		if name != tc.wantName || inline != tc.wantInline {
			t.Errorf("flagTokenName(%q) = (%q, %v), want (%q, %v)", tc.arg, name, inline, tc.wantName, tc.wantInline)
		}
	}
}

func TestGlobalFlagSpecsCoversAllPersistentFlags(t *testing.T) {
	opts := &rootOptions{}
	cmd, _ := newRootCommand(opts)
	specs := globalFlagSpecs(cmd)

	// PersistentFlags에 등록된 모든 플래그(단축 포함)가 전역 스펙에 있어야 한다.
	for _, flag := range cmd.PersistentFlags().All() {
		if _, ok := specs[flag.Name]; !ok {
			t.Errorf("전역 플래그 스펙에 --%s 누락", flag.Name)
		}
		if flag.Shorthand != "" {
			if _, ok := specs[flag.Shorthand]; !ok {
				t.Errorf("전역 플래그 스펙에 -%s 누락", flag.Shorthand)
			}
		}
	}

	// 값이 있는 플래그와 없는 플래그가 올바르게 구분되어야 한다.
	if !specs["model"] {
		t.Error("--model은 값을 갖는 플래그로 표시되어야 함")
	}
	if specs["yes"] {
		t.Error("--yes는 값을 갖지 않는 플래그로 표시되어야 함")
	}
}
