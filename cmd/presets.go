package cmd

import "ollama_client/internal/config"

// explainBuiltinPrompt는 코드/에러 설명용 내장 프리셋 시스템 프롬프트다. (구 explain 명령)
const explainBuiltinPrompt = `You are a code and error explanation assistant. Explain the given content clearly and concisely.
Cover: what it does, how it works, and any important details a developer should know.
Be specific and practical. Avoid restating the obvious.`

// reviewBuiltinPrompt는 코드/diff 리뷰용 내장 프리셋 시스템 프롬프트다. (구 review 명령, 기본 focus=all)
// 특정 영역에 집중하려면 instruction에 "focus on security" 등을 덧붙인다.
const reviewBuiltinPrompt = `You are a code reviewer. Review the given code or diff.
Cover correctness, security, performance, and style. Prioritize the most impactful issues.
Be specific: mention identifiers and line numbers when possible. Be concise and actionable.`

// builtinPresets는 내장 시스템 프롬프트 프리셋이다. pipe --preset에서 사용자 프리셋과 함께 조회된다.
var builtinPresets = map[string]string{
	"explain": explainBuiltinPrompt,
	"review":  reviewBuiltinPrompt,
}

// resolvePreset은 프리셋 이름으로 시스템 프롬프트를 찾는다.
// 사용자 정의 프리셋이 우선하며, 없으면 내장 프리셋을 조회한다.
func resolvePreset(cfg config.Config, name string) (string, bool) {
	if p, ok := cfg.Presets[name]; ok {
		return p, true
	}
	if p, ok := builtinPresets[name]; ok {
		return p, true
	}
	return "", false
}
