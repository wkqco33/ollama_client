package cmd

import (
	"fmt"
	"io"
	"strings"

	"ollama_client/internal/app"
	"ollama_client/internal/apperrors"
	"ollama_client/internal/modelprofile"
	"ollama_client/internal/tools"
)

const chatSlashHelp = `슬래시 명령어:
  /help              이 도움말 출력
  /clear             대화 컨텍스트 초기화
  /model <이름>      대화 중 모델 전환
  /profile <이름>    프로파일 전환 (auto|manual|small|gemma|qwen|llama3|deepseek)`

const runSlashHelp = `슬래시 명령어:
  /help              이 도움말 출력
  /tools             활성 도구 목록 출력
  /clear             메모리 초기화
  /model <이름>      대화 중 모델 전환
  /profile <이름>    프로파일 전환 (auto|manual|small|gemma|qwen|llama3|deepseek)`

func slashApplyModel(name string, runtime *app.Runtime) {
	runtime.Config.Model = name
}

func slashApplyProfile(name string, runtime *app.Runtime) error {
	valid := false
	for _, p := range validProfiles {
		if p == name {
			valid = true
			break
		}
	}
	if !valid {
		return apperrors.New(apperrors.KindUsage, "cmd.slash.profile",
			fmt.Sprintf("유효하지 않은 프로파일: '%s'. 가능한 값: %s", name, strings.Join(validProfiles, ", ")), nil)
	}
	runtime.Config.ModelProfile = name
	runtime.Config, _ = modelprofile.Apply(runtime.Config)
	return nil
}

func slashPrintTools(w io.Writer, specs []tools.Spec) {
	if len(specs) == 0 {
		fmt.Fprintln(w, "등록된 도구가 없습니다.")
		return
	}
	fmt.Fprintf(w, "활성 도구 (%d개):\n", len(specs))
	for _, s := range specs {
		desc := s.Description
		if len([]rune(desc)) > 60 {
			desc = string([]rune(desc)[:60]) + "…"
		}
		fmt.Fprintf(w, "  %-24s %s\n", s.Name, desc)
	}
}
