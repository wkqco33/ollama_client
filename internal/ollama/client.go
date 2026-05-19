package ollama

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"ollama_client/internal/apperrors"
)

type Client struct {
	baseURL    string
	httpClient *http.Client
	logger     *slog.Logger
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Stream   bool      `json:"stream"`
}

type ChatStreamResponse struct {
	Model              string  `json:"model"`
	Message            Message `json:"message"`
	Done               bool    `json:"done"`
	Error              string  `json:"error,omitempty"`
	TotalDuration      int64   `json:"total_duration,omitempty"`
	LoadDuration       int64   `json:"load_duration,omitempty"`
	PromptEvalCount    int     `json:"prompt_eval_count,omitempty"`
	PromptEvalDuration int64   `json:"prompt_eval_duration,omitempty"`
	EvalCount          int     `json:"eval_count,omitempty"`
	EvalDuration       int64   `json:"eval_duration,omitempty"`
}

type ChatResponse struct {
	Model              string  `json:"model"`
	Message            Message `json:"message"`
	Done               bool    `json:"done"`
	Error              string  `json:"error,omitempty"`
	TotalDuration      int64   `json:"total_duration,omitempty"`
	LoadDuration       int64   `json:"load_duration,omitempty"`
	PromptEvalCount    int     `json:"prompt_eval_count,omitempty"`
	PromptEvalDuration int64   `json:"prompt_eval_duration,omitempty"`
	EvalCount          int     `json:"eval_count,omitempty"`
	EvalDuration       int64   `json:"eval_duration,omitempty"`
}

func NewClient(baseURL string, timeout time.Duration, logger *slog.Logger) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
		logger: logger,
	}
}

func (c *Client) ChatStream(ctx context.Context, req ChatRequest, onChunk func(ChatStreamResponse) error) error {
	payload, err := json.Marshal(req)
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "ollama.ChatStream", "요청 본문을 직렬화하지 못했습니다", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "ollama.ChatStream", "HTTP 요청을 생성하지 못했습니다", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	c.logger.Debug("ollama request",
		"url", httpReq.URL.String(),
		"model", req.Model,
		"message_count", len(req.Messages),
		"payload_bytes", len(payload),
	)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return apperrors.New(apperrors.KindModel, "ollama.ChatStream", "Ollama 서버 호출에 실패했습니다", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		return apperrors.New(apperrors.KindModel, "ollama.ChatStream", "Ollama 서버가 오류를 반환했습니다: "+strings.TrimSpace(string(body)), nil)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var chunks int
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		var chunk ChatStreamResponse
		if err := json.Unmarshal(line, &chunk); err != nil {
			return apperrors.New(apperrors.KindModel, "ollama.ChatStream", "Ollama 스트림 응답을 해석하지 못했습니다", err)
		}
		if chunk.Error != "" {
			return apperrors.New(apperrors.KindModel, "ollama.ChatStream", chunk.Error, nil)
		}

		chunks++
		if err := onChunk(chunk); err != nil {
			return apperrors.New(apperrors.KindIO, "ollama.ChatStream", "스트림 출력을 기록하지 못했습니다", err)
		}
		if chunk.Done {
			break
		}
	}

	if err := scanner.Err(); err != nil {
		return apperrors.New(apperrors.KindModel, "ollama.ChatStream", "Ollama 스트림을 읽지 못했습니다", err)
	}

	c.logger.Debug("ollama stream completed", "chunks", chunks)
	return nil
}

func (c *Client) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return ChatResponse{}, apperrors.New(apperrors.KindInternal, "ollama.Chat", "요청 본문을 직렬화하지 못했습니다", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		return ChatResponse{}, apperrors.New(apperrors.KindInternal, "ollama.Chat", "HTTP 요청을 생성하지 못했습니다", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	c.logger.Debug("ollama request",
		"url", httpReq.URL.String(),
		"model", req.Model,
		"message_count", len(req.Messages),
		"payload_bytes", len(payload),
		"stream", req.Stream,
	)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return ChatResponse{}, apperrors.New(apperrors.KindModel, "ollama.Chat", "Ollama 서버 호출에 실패했습니다", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		return ChatResponse{}, apperrors.New(apperrors.KindModel, "ollama.Chat", "Ollama 서버가 오류를 반환했습니다: "+strings.TrimSpace(string(body)), nil)
	}

	var result ChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return ChatResponse{}, apperrors.New(apperrors.KindModel, "ollama.Chat", "Ollama 응답을 해석하지 못했습니다", err)
	}
	if result.Error != "" {
		return ChatResponse{}, apperrors.New(apperrors.KindModel, "ollama.Chat", result.Error, nil)
	}

	return result, nil
}
