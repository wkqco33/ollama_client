package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"ollama_client/internal/apperrors"
)

type Client struct {
	baseURL    string
	httpClient *http.Client
	// pullClient는 장시간 모델 pull용으로 타임아웃이 없다. 테스트에서 교체한다.
	pullClient *http.Client
	logger     *slog.Logger
	// apiKey는 Gemini 폴백/강제 우회용. 기본값은 GEMINI_API_KEY 환경변수.
	apiKey string
}

type Message struct {
	Role     string   `json:"role"`
	Content  string   `json:"content"`
	Thinking string   `json:"thinking,omitempty"`
	Images   []string `json:"images,omitempty"`
}

type ChatRequest struct {
	Model    string         `json:"model"`
	Messages []Message      `json:"messages"`
	Stream   bool           `json:"stream"`
	Think    *bool          `json:"think,omitempty"`
	Format   any            `json:"format,omitempty"`
	Options  map[string]any `json:"options,omitempty"`
}

type ModelInfo struct {
	Name       string    `json:"name"`
	ModifiedAt time.Time `json:"modified_at"`
	Size       int64     `json:"size"`
}

type PullProgress struct {
	Status    string `json:"status"`
	Digest    string `json:"digest,omitempty"`
	Total     int64  `json:"total,omitempty"`
	Completed int64  `json:"completed,omitempty"`
}

type ChatStreamResponse struct {
	Model              string  `json:"model"`
	Message            Message `json:"message"`
	Done               bool    `json:"done"`
	DoneReason         string  `json:"done_reason,omitempty"` // "stop" | "length" | ""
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
	DoneReason         string  `json:"done_reason,omitempty"` // "stop" | "length" | ""
	Error              string  `json:"error,omitempty"`
	TotalDuration      int64   `json:"total_duration,omitempty"`
	LoadDuration       int64   `json:"load_duration,omitempty"`
	PromptEvalCount    int     `json:"prompt_eval_count,omitempty"`
	PromptEvalDuration int64   `json:"prompt_eval_duration,omitempty"`
	EvalCount          int     `json:"eval_count,omitempty"`
	EvalDuration       int64   `json:"eval_duration,omitempty"`
}

func NewClient(baseURL string, timeout time.Duration, logger *slog.Logger) *Client {
	c := &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
		logger: logger,
		apiKey: os.Getenv("GEMINI_API_KEY"),
	}
	// pull은 장시간 실행되므로 타임아웃 없는 별도 클라이언트를 사용한다.
	c.pullClient = &http.Client{Transport: c.httpClient.Transport}
	return c
}

// SetGeminiAPIKey는 Gemini API 키를 주입한다. 테스트용.
func (c *Client) SetGeminiAPIKey(key string) {
	c.apiKey = key
}

// geminiAPIKey는 주입된 키 또는 환경변수 값을 반환한다.
func (c *Client) geminiAPIKey() string {
	if c.apiKey != "" {
		return c.apiKey
	}
	return os.Getenv("GEMINI_API_KEY")
}

func (c *Client) ChatStream(ctx context.Context, req ChatRequest, onChunk func(ChatStreamResponse) error) error {
	// 강제 Gemini 우회 규칙 체크
	if text, forced, err := c.geminiForce(ctx, req); forced {
		if err != nil {
			return err
		}
		return onChunk(ChatStreamResponse{Message: Message{Role: "assistant", Content: text}, Done: true})
	}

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
	if err != nil || (resp != nil && resp.StatusCode != http.StatusOK) {
		localErr := c.localCallError(err, resp)
		if text, ok := c.geminiFallback(ctx, req, localErr); ok {
			return onChunk(ChatStreamResponse{Message: Message{Role: "assistant", Content: text}, Done: true})
		}
		if err != nil {
			return apperrors.New(apperrors.KindModel, "ollama.ChatStream", "Ollama 서버 호출에 실패했습니다", err)
		}
		return apperrors.New(apperrors.KindModel, "ollama.ChatStream", localErr.Error(), nil)
	}
	defer resp.Body.Close()

	decoder := json.NewDecoder(resp.Body)
	var chunks int
	for {
		var chunk ChatStreamResponse
		if err := decoder.Decode(&chunk); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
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

	c.logger.Debug("ollama stream completed", "chunks", chunks)
	return nil
}

func (c *Client) ListModels(ctx context.Context) ([]ModelInfo, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/tags", nil)
	if err != nil {
		return nil, apperrors.New(apperrors.KindInternal, "ollama.ListModels", "HTTP 요청을 생성하지 못했습니다", err)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, apperrors.New(apperrors.KindModel, "ollama.ListModels", "Ollama 서버 호출에 실패했습니다", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024))
		return nil, apperrors.New(apperrors.KindModel, "ollama.ListModels", "Ollama 서버가 오류를 반환했습니다: "+strings.TrimSpace(string(body)), nil)
	}

	var result struct {
		Models []ModelInfo `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, apperrors.New(apperrors.KindModel, "ollama.ListModels", "모델 목록 응답을 해석하지 못했습니다", err)
	}
	return result.Models, nil
}

func (c *Client) PullModel(ctx context.Context, name string, onProgress func(PullProgress)) error {
	payload, err := json.Marshal(map[string]any{"name": name, "stream": true})
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "ollama.PullModel", "요청 본문을 직렬화하지 못했습니다", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/pull", bytes.NewReader(payload))
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "ollama.PullModel", "HTTP 요청을 생성하지 못했습니다", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.pullClient.Do(httpReq)
	if err != nil {
		return apperrors.New(apperrors.KindModel, "ollama.PullModel", "Ollama 서버 호출에 실패했습니다", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024))
		return apperrors.New(apperrors.KindModel, "ollama.PullModel", "Ollama 서버가 오류를 반환했습니다: "+strings.TrimSpace(string(body)), nil)
	}

	decoder := json.NewDecoder(resp.Body)
	for {
		var p PullProgress
		if err := decoder.Decode(&p); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return apperrors.New(apperrors.KindModel, "ollama.PullModel", "pull 응답을 해석하지 못했습니다", err)
		}
		if onProgress != nil {
			onProgress(p)
		}
		if p.Status == "success" {
			break
		}
	}
	return nil
}

func (c *Client) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	// 강제 Gemini 우회 규칙 체크
	if text, forced, err := c.geminiForce(ctx, req); forced {
		if err != nil {
			return ChatResponse{}, err
		}
		return ChatResponse{Message: Message{Role: "assistant", Content: text}}, nil
	}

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
	if err != nil || (resp != nil && resp.StatusCode != http.StatusOK) {
		localErr := c.localCallError(err, resp)
		if text, ok := c.geminiFallback(ctx, req, localErr); ok {
			return ChatResponse{Message: Message{Role: "assistant", Content: text}}, nil
		}
		if err != nil {
			return ChatResponse{}, apperrors.New(apperrors.KindModel, "ollama.Chat", "Ollama 서버 호출에 실패했습니다", err)
		}
		return ChatResponse{}, apperrors.New(apperrors.KindModel, "ollama.Chat", localErr.Error(), nil)
	}
	defer resp.Body.Close()

	var result ChatResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return ChatResponse{}, apperrors.New(apperrors.KindModel, "ollama.Chat", "Ollama 응답을 해석하지 못했습니다", err)
	}
	if result.Error != "" {
		return ChatResponse{}, apperrors.New(apperrors.KindModel, "ollama.Chat", result.Error, nil)
	}

	return result, nil
}

// localCallError는 Ollama 호출 결과를 단일 에러로 정규화한다.
// 전송 자체가 실패하면 err를, 비정상 상태 코드면 응답 본문을 담은 에러를 반환한다.
func (c *Client) localCallError(err error, resp *http.Response) error {
	if err != nil {
		return err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	_ = resp.Body.Close()
	return fmt.Errorf("서버가 오류를 반환했습니다: %s", strings.TrimSpace(string(body)))
}

// geminiForce는 강제 Gemini 우회 규칙에 해당하면 Gemini 응답 텍스트를 반환한다.
// forced==false면 규칙 미해당이며 호출 측은 일반 Ollama 경로로 진행해야 한다.
func (c *Client) geminiForce(ctx context.Context, req ChatRequest) (text string, forced bool, err error) {
	if !c.shouldForceGemini(req) {
		return "", false, nil
	}
	c.logger.Info("강제 Gemini 우회 규칙 감지. Gemini API로 즉시 요청을 보냅니다.")
	res, callErr := CallGeminiAPI(ctx, "", req.Messages)
	if callErr != nil {
		c.logger.Error("강제 Gemini API 호출 실패", "error", callErr)
		return "", true, callErr
	}
	return res, true, nil
}

// geminiFallback은 로컬 Ollama 호출 실패 시 GEMINI_API_KEY가 있으면 폴백을 시도한다.
// ok==false면 폴백 불가(키 없음 또는 호출 실패)이며 호출 측은 원래 에러를 반환해야 한다.
func (c *Client) geminiFallback(ctx context.Context, req ChatRequest, localErr error) (text string, ok bool) {
	if c.geminiAPIKey() == "" {
		return "", false
	}
	c.logger.Warn("로컬 Ollama 호출 실패. Gemini API로 자동 폴백합니다...", "error", localErr)
	res, callErr := CallGeminiAPI(ctx, "", req.Messages)
	if callErr != nil {
		c.logger.Error("Gemini 폴백 호출 실패", "error", callErr)
		return "", false
	}
	return res, true
}

func (c *Client) shouldForceGemini(req ChatRequest) bool {
	if c.geminiAPIKey() == "" {
		return false
	}
	if req.Model == "gemini" || req.Model == "cloud" {
		return true
	}
	if len(req.Messages) > 0 {
		lastMsg := req.Messages[len(req.Messages)-1]
		if lastMsg.Role == "user" {
			content := strings.ToLower(lastMsg.Content)
			if strings.Contains(content, "[gemini]") || strings.Contains(content, "[cloud]") {
				return true
			}
		}
	}
	return false
}

func (c *Client) GetEmbeddings(ctx context.Context, model string, prompt string) ([]float32, error) {
	reqBody, err := json.Marshal(map[string]any{
		"model":  model,
		"prompt": prompt,
	})
	if err != nil {
		return nil, apperrors.New(apperrors.KindInternal, "ollama.GetEmbeddings", "요청 본문을 직렬화하지 못했습니다", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/embeddings", bytes.NewReader(reqBody))
	if err != nil {
		return nil, apperrors.New(apperrors.KindInternal, "ollama.GetEmbeddings", "HTTP 요청을 생성하지 못했습니다", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, apperrors.New(apperrors.KindModel, "ollama.GetEmbeddings", "Ollama 서버 호출에 실패했습니다", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		return nil, apperrors.New(apperrors.KindModel, "ollama.GetEmbeddings", "Ollama 서버가 오류를 반환했습니다: "+strings.TrimSpace(string(body)), nil)
	}

	var result struct {
		Embedding []float32 `json:"embedding"`
		Error     string    `json:"error,omitempty"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, apperrors.New(apperrors.KindModel, "ollama.GetEmbeddings", "임베딩 응답을 해석하지 못했습니다", err)
	}
	if result.Error != "" {
		return nil, apperrors.New(apperrors.KindModel, "ollama.GetEmbeddings", result.Error, nil)
	}

	return result.Embedding, nil
}

// GetEmbeddingsBatch는 여러 텍스트의 임베딩을 /api/embed로 한 번에 요청한다.
// 서버가 배치 입력을 지원하지 않으면 오류를 반환하며, 호출자는 순차 호출로 폴백한다.
func (c *Client) GetEmbeddingsBatch(ctx context.Context, model string, prompts []string) ([][]float32, error) {
	if len(prompts) == 0 {
		return nil, nil
	}

	reqBody, err := json.Marshal(map[string]any{
		"model": model,
		"input": prompts,
	})
	if err != nil {
		return nil, apperrors.New(apperrors.KindInternal, "ollama.GetEmbeddingsBatch", "요청 본문을 직렬화하지 못했습니다", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/embed", bytes.NewReader(reqBody))
	if err != nil {
		return nil, apperrors.New(apperrors.KindInternal, "ollama.GetEmbeddingsBatch", "HTTP 요청을 생성하지 못했습니다", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, apperrors.New(apperrors.KindModel, "ollama.GetEmbeddingsBatch", "Ollama 서버 호출에 실패했습니다", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		return nil, apperrors.New(apperrors.KindModel, "ollama.GetEmbeddingsBatch", "Ollama 서버가 오류를 반환했습니다: "+strings.TrimSpace(string(body)), nil)
	}

	var result struct {
		Embeddings [][]float32 `json:"embeddings"`
		Error      string      `json:"error,omitempty"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, apperrors.New(apperrors.KindModel, "ollama.GetEmbeddingsBatch", "임베딩 응답을 해석하지 못했습니다", err)
	}
	if result.Error != "" {
		return nil, apperrors.New(apperrors.KindModel, "ollama.GetEmbeddingsBatch", result.Error, nil)
	}
	if len(result.Embeddings) != len(prompts) {
		return nil, apperrors.New(apperrors.KindModel, "ollama.GetEmbeddingsBatch",
			fmt.Sprintf("임베딩 개수가 요청과 다릅니다 (요청 %d, 응답 %d)", len(prompts), len(result.Embeddings)), nil)
	}

	return result.Embeddings, nil
}
