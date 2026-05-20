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
	if profile == "small" {
		set.OrchestratorRules = smallOrchestratorRules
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

const smallOrchestratorRules = `JSON 한 개만 출력한다. 다른 텍스트 없음.
{"type":"tool","tool":"도구명","arguments":{...}}
{"type":"final","message":"최종 응답"}

- 코드 블록 금지
- 도구 결과가 있으면 반드시 final 응답
- 도구가 실패하면 다른 방법 시도 또는 final`

func Default() Set {
	return Set{
		ChatSystem:         "너는 로컬 CLI에서 동작하는 간결한 sLLM 어시스턴트다. 불필요하게 길게 말하지 말고, 필요한 경우에만 도구 사용을 유도하라.",
		OrchestratorSystem: "너는 JSON으로만 답하는 sLLM 보조 에이전트다.",
		OrchestratorRules: `반드시 JSON 한 개만 출력한다. 형식은 아래 둘 중 하나다.
{"type":"final","message":"사용자에게 보여줄 최종 응답"}
{"type":"tool","tool":"도구명","arguments":{...},"reason":"왜 이 도구가 필요한지 짧게"}

예시:
{"type":"tool","tool":"file_read","arguments":{"path":"README.md"},"reason":"파일 내용 확인"}
{"type":"tool","tool":"mcp_public_api_get_exchange_rates","arguments":{},"reason":"최신 환율 조회"}
{"type":"tool","tool":"mcp_public_api_get_weather_forecast","arguments":{"location":"고양시"},"reason":"날씨 확인"}
{"type":"final","message":"현재 고양시 날씨는 맑고 기온은 20도입니다."}

규칙:
- JSON만 출력한다. 앞뒤에 어떤 텍스트도 없다.
- 코드 블록(` + "`" + "`" + "`" + `)을 사용하지 않는다.
- 한 번에 하나의 도구만 호출한다.
- 인자가 없거나 모를 때는 "arguments":{}로 호출한다.
- 도구 목록 질문에는 final로 목록을 직접 나열한다.
- 도구가 실패했으면 같은 도구를 다시 호출하지 않는다.
- 대화 로그에 도구 결과(tool[...])가 있으면 반드시 final 응답을 작성한다.
- 도구 결과를 근거로만 답한다.`,
	}
}
