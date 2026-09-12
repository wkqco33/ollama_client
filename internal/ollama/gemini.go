package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"ollama_client/internal/apperrors"
)

type GeminiPart struct {
	Text string `json:"text"`
}

type GeminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []GeminiPart `json:"parts"`
}

type GeminiSystemInstruction struct {
	Parts []GeminiPart `json:"parts"`
}

type GeminiRequest struct {
	Contents          []GeminiContent          `json:"contents"`
	SystemInstruction *GeminiSystemInstruction `json:"systemInstruction,omitempty"`
}

type GeminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
}

const defaultGeminiModel = "gemini-1.5-flash"

// geminiEndpoint는 모델명을 받아 generateContent 엔드포인트 URL을 만든다.
// 테스트에서 httptest 서버로 우회하기 위해 함수 변수로 둔다. 키는 별도 쿼리 파라미터로 부착된다.
var geminiEndpoint = func(model string) string {
	return "https://generativelanguage.googleapis.com/v1beta/models/" + model + ":generateContent"
}

// geminiModel은 사용할 Gemini 모델명을 반환한다.
// 환경변수 GEMINI_MODEL로 재정의할 수 있으며, 없으면 기본값을 사용한다.
func geminiModel() string {
	if m := strings.TrimSpace(os.Getenv("GEMINI_MODEL")); m != "" {
		return m
	}
	return defaultGeminiModel
}

// geminiRouteToken은 호스트 라우팅 제어 토큰([gemini]/[cloud], 대소문자 무관)을 매칭한다.
// 이 토큰은 모델로 보낼 내용이 아니므로 Gemini 요청을 만들 때 제거한다.
var geminiRouteToken = regexp.MustCompile(`(?i)\s*\[(?:gemini|cloud)\]\s*`)

func stripRouteTokens(s string) string {
	return strings.TrimSpace(geminiRouteToken.ReplaceAllString(s, " "))
}

// buildGeminiRequest는 Ollama 메시지 목록을 Gemini 요청 형식으로 매핑한다.
// system 역할은 systemInstruction으로, assistant 역할은 model 역할로 변환하며,
// 호스트 라우팅 토큰([gemini]/[cloud])은 본문에서 제거한다.
func buildGeminiRequest(systemPrompt string, messages []Message) GeminiRequest {
	systemPrompt = stripRouteTokens(systemPrompt)
	contents := make([]GeminiContent, 0, len(messages))
	for _, msg := range messages {
		// system 역할은 systemInstruction으로 넘기므로 제외
		if msg.Role == "system" {
			if systemPrompt == "" {
				systemPrompt = stripRouteTokens(msg.Content)
			}
			continue
		}
		role := "user"
		if msg.Role == "assistant" {
			role = "model"
		}
		contents = append(contents, GeminiContent{
			Role:  role,
			Parts: []GeminiPart{{Text: stripRouteTokens(msg.Content)}},
		})
	}

	var req GeminiRequest
	req.Contents = contents
	if systemPrompt != "" {
		req.SystemInstruction = &GeminiSystemInstruction{
			Parts: []GeminiPart{{Text: systemPrompt}},
		}
	}
	return req
}

// CallGeminiAPI는 환경변수 GEMINI_API_KEY로 Gemini generateContent API를 직접 호출합니다.
// 모델명은 GEMINI_MODEL 환경변수로 재정의할 수 있습니다(기본값: gemini-1.5-flash).
func CallGeminiAPI(ctx context.Context, systemPrompt string, messages []Message) (string, error) {
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		return "", apperrors.New(apperrors.KindConfig, "gemini.Call", "GEMINI_API_KEY 환경변수가 설정되지 않았습니다", nil)
	}

	req := buildGeminiRequest(systemPrompt, messages)

	payload, err := json.Marshal(req)
	if err != nil {
		return "", apperrors.New(apperrors.KindInternal, "gemini.Call", "Gemini 요청 JSON 변환 실패", err)
	}

	// API 키는 URL 쿼리가 아니라 헤더로 전달한다. 쿼리 문자열은 프록시·서버 로그에 남을 수 있다.
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, geminiEndpoint(geminiModel()), bytes.NewReader(payload))
	if err != nil {
		return "", apperrors.New(apperrors.KindInternal, "gemini.Call", "Gemini HTTP 요청 생성 실패", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-goog-api-key", apiKey)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		return "", apperrors.New(apperrors.KindModel, "gemini.Call", "Gemini API 호출 중 네트워크 오류 발생", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024))
		return "", apperrors.New(apperrors.KindModel, "gemini.Call", fmt.Sprintf("Gemini 서버 오류 (%d): %s", resp.StatusCode, strings.TrimSpace(string(body))), nil)
	}

	var geminiResp GeminiResponse
	if err := json.NewDecoder(resp.Body).Decode(&geminiResp); err != nil {
		return "", apperrors.New(apperrors.KindModel, "gemini.Call", "Gemini 응답 JSON 해석 실패", err)
	}

	if len(geminiResp.Candidates) == 0 || len(geminiResp.Candidates[0].Content.Parts) == 0 {
		return "", apperrors.New(apperrors.KindModel, "gemini.Call", "Gemini로부터 올바른 응답을 수신하지 못했습니다 (비어 있음)", nil)
	}

	return geminiResp.Candidates[0].Content.Parts[0].Text, nil
}
