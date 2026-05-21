package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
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

// CallGeminiAPI는 환경변수 GEMINI_API_KEY를 사용하여 Gemini 1.5 Flash API를 직접 호출합니다.
func CallGeminiAPI(ctx context.Context, systemPrompt string, messages []Message) (string, error) {
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		return "", fmt.Errorf("GEMINI_API_KEY 환경변수가 설정되지 않았습니다")
	}

	contents := make([]GeminiContent, 0, len(messages))
	for _, msg := range messages {
		// system 역할은 systemInstruction으로 넘기므로 제외
		if msg.Role == "system" {
			if systemPrompt == "" {
				systemPrompt = msg.Content
			}
			continue
		}
		role := "user"
		if msg.Role == "assistant" {
			role = "model"
		}
		contents = append(contents, GeminiContent{
			Role:  role,
			Parts: []GeminiPart{{Text: msg.Content}},
		})
	}

	var req GeminiRequest
	req.Contents = contents
	if systemPrompt != "" {
		req.SystemInstruction = &GeminiSystemInstruction{
			Parts: []GeminiPart{{Text: systemPrompt}},
		}
	}

	payload, err := json.Marshal(req)
	if err != nil {
		return "", apperrors.New(apperrors.KindInternal, "gemini.Call", "Gemini 요청 JSON 변환 실패", err)
	}

	url := "https://generativelanguage.googleapis.com/v1beta/models/gemini-1.5-flash:generateContent?key=" + apiKey
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "", apperrors.New(apperrors.KindInternal, "gemini.Call", "Gemini HTTP 요청 생성 실패", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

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
