package prompt

import (
	"fmt"
	"regexp"
	"strings"

	"ollama_client/internal/ollama"
)

var multipleNewlinesRegex = regexp.MustCompile(`\n{3,}`)

// MinimizeText는 연속적인 개행이나 공백을 줄여 텍스트의 크기를 최소화합니다.
func MinimizeText(text string) string {
	text = multipleNewlinesRegex.ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text)
}

// LimitTextMiddleTruncate는 텍스트가 maxLen을 초과할 때 앞부분과 뒷부분을 남기고 중간을 자릅니다.
func LimitTextMiddleTruncate(text string, maxLen int) string {
	if len(text) <= maxLen || maxLen <= 100 {
		return text
	}
	half := (maxLen - 50) / 2
	prefix := text[:half]
	suffix := text[len(text)-half:]
	removed := len(text) - (half * 2)
	return fmt.Sprintf("%s\n... [중략: %d자 축소됨] ...\n%s", prefix, removed, suffix)
}

// TrimHistory는 메시지 히스토리의 총 글자 수가 budget을 초과하지 않도록 
// 오래된 메시지 내의 도구 출력 등 방대한 데이터의 중간을 자르는 방식으로 동적 트리밍합니다.
func TrimHistory(messages []ollama.Message, budget int) []ollama.Message {
	if budget <= 0 {
		return messages
	}

	// 1단계: 모든 메시지의 개행 문자 최소화
	for i := range messages {
		messages[i].Content = MinimizeText(messages[i].Content)
	}

	// 2단계: 여전히 버젯을 초과하는지 계산
	totalLen := 0
	for _, m := range messages {
		totalLen += len(m.Content)
	}

	if totalLen <= budget {
		return messages
	}

	// 3단계: 도구(tool) 성격의 메시지나 어시스턴트 메시지 내 도구 실행 결과 축소 시도
	// 오래된 메시지부터 차례대로 큰 텍스트를 찾아 중간 생략 적용
	targetMaxLen := 2000
	for targetMaxLen >= 500 && totalLen > budget {
		for i := 0; i < len(messages)-1; i++ { // 마지막 메시지는 최근 질의이므로 가능한 보존
			if len(messages[i].Content) > targetMaxLen {
				oldLen := len(messages[i].Content)
				messages[i].Content = LimitTextMiddleTruncate(messages[i].Content, targetMaxLen)
				totalLen -= (oldLen - len(messages[i].Content))
				if totalLen <= budget {
					break
				}
			}
		}
		targetMaxLen /= 2 // 점진적으로 더 엄격하게 자름
	}

	// 4단계: 만약 그래도 버젯을 초과하면 가장 오래된 메시지부터 버린다
	// 단, 첫 번째 시스템 프롬프트(만약 존재한다면)는 지우지 않고 보존
	for totalLen > budget && len(messages) > 1 {
		removeIdx := 0
		if messages[0].Role == "system" {
			if len(messages) == 2 {
				// 시스템과 최신 메시지만 남았는데도 초과했다면 최신 메시지를 강제 절삭한다.
				lastIdx := 1
				maxAllowed := budget - len(messages[0].Content) - 100
				if maxAllowed < 200 {
					maxAllowed = 200
				}
				messages[lastIdx].Content = LimitTextMiddleTruncate(messages[lastIdx].Content, maxAllowed)
				break
			}
			removeIdx = 1
		}
		totalLen -= len(messages[removeIdx].Content)
		messages = append(messages[:removeIdx], messages[removeIdx+1:]...)
	}

	return messages
}
