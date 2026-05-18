package prompt

import (
	"os"
	"path/filepath"

	"ollama_client/internal/config"
)

type Set struct {
	ChatSystem         string
	OrchestratorSystem string
	OrchestratorRules  string
}

func Load(cfg config.Config) Set {
	set := Default()
	profile := cfg.PromptProfile
	if profile == "" {
		profile = "default"
	}

	load := func(name, fallback string) string {
		path := filepath.Join(cfg.PromptTemplateDir, profile+"."+name+".txt")
		data, err := os.ReadFile(path)
		if err != nil {
			return fallback
		}
		if len(data) == 0 {
			return fallback
		}
		return string(data)
	}

	set.ChatSystem = load("chat_system", set.ChatSystem)
	set.OrchestratorSystem = load("orchestrator_system", set.OrchestratorSystem)
	set.OrchestratorRules = load("orchestrator_rules", set.OrchestratorRules)
	return set
}

func Default() Set {
	return Set{
		ChatSystem:         "너는 로컬 CLI에서 동작하는 간결한 sLLM 어시스턴트다. 불필요하게 길게 말하지 말고, 필요한 경우에만 도구 사용을 유도하라.",
		OrchestratorSystem: "너는 JSON으로만 답하는 sLLM 보조 에이전트다.",
		OrchestratorRules: `반드시 JSON 한 개만 출력한다. 형식은 아래 둘 중 하나다.
{"type":"final","message":"사용자에게 보여줄 최종 응답"}
{"type":"tool","tool":"도구명","arguments":{...},"reason":"왜 이 도구가 필요한지 짧게"}

규칙:
- 한 번에 하나의 도구만 호출한다.
- 도구가 필요 없으면 final을 반환한다.
- JSON 외의 텍스트를 섞지 않는다.
- 도구 결과를 근거로만 답한다.`,
	}
}
