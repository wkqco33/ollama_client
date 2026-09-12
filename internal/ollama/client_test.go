package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestClient() *Client {
	return NewClient("http://127.0.0.1:11434", time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestShouldForceGemini(t *testing.T) {
	c := newTestClient()

	cases := []struct {
		name   string
		apiKey string
		req    ChatRequest
		want   bool
	}{
		{
			name:   "키 없으면 강제하지 않음",
			apiKey: "",
			req:    ChatRequest{Model: "gemini"},
			want:   false,
		},
		{
			name:   "model gemini",
			apiKey: "k",
			req:    ChatRequest{Model: "gemini"},
			want:   true,
		},
		{
			name:   "model cloud",
			apiKey: "k",
			req:    ChatRequest{Model: "cloud"},
			want:   true,
		},
		{
			name:   "본문 [gemini] 키워드",
			apiKey: "k",
			req:    ChatRequest{Model: "llama3.2", Messages: []Message{{Role: "user", Content: "요약해줘 [gemini]"}}},
			want:   true,
		},
		{
			name:   "본문 [CLOUD] 대소문자 무시",
			apiKey: "k",
			req:    ChatRequest{Model: "llama3.2", Messages: []Message{{Role: "user", Content: "분석 [CLOUD]"}}},
			want:   true,
		},
		{
			name:   "키워드가 user가 아닌 메시지에 있으면 무시",
			apiKey: "k",
			req:    ChatRequest{Model: "llama3.2", Messages: []Message{{Role: "assistant", Content: "[gemini]"}}},
			want:   false,
		},
		{
			name:   "일반 로컬 요청",
			apiKey: "k",
			req:    ChatRequest{Model: "llama3.2", Messages: []Message{{Role: "user", Content: "안녕"}}},
			want:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GEMINI_API_KEY", tc.apiKey)
			if got := c.shouldForceGemini(tc.req); got != tc.want {
				t.Errorf("shouldForceGemini = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSetGeminiAPIKey_OverridesEnv(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "from-env")
	c := newTestClient()
	if c.geminiAPIKey() != "from-env" {
		t.Errorf("기본값은 환경변수를 사용해야 함: %q", c.geminiAPIKey())
	}
	c.SetGeminiAPIKey("injected")
	if c.geminiAPIKey() != "injected" {
		t.Errorf("SetGeminiAPIKey() 후 = %q, want injected", c.geminiAPIKey())
	}
}

func TestBuildGeminiRequest(t *testing.T) {
	messages := []Message{
		{Role: "system", Content: "너는 도우미다"},
		{Role: "user", Content: "안녕"},
		{Role: "assistant", Content: "반가워"},
		{Role: "user", Content: "잘가"},
	}

	req := buildGeminiRequest("", messages)

	if req.SystemInstruction == nil || len(req.SystemInstruction.Parts) != 1 ||
		req.SystemInstruction.Parts[0].Text != "너는 도우미다" {
		t.Fatalf("system 역할이 systemInstruction으로 매핑되지 않음: %+v", req.SystemInstruction)
	}

	// system은 contents에서 제외되어 3개만 남아야 한다.
	if len(req.Contents) != 3 {
		t.Fatalf("contents 길이 = %d, want 3", len(req.Contents))
	}

	wantRoles := []string{"user", "model", "user"}
	for i, want := range wantRoles {
		if req.Contents[i].Role != want {
			t.Errorf("contents[%d].Role = %q, want %q", i, req.Contents[i].Role, want)
		}
	}
}

func TestBuildGeminiRequest_ExplicitSystemPromptWins(t *testing.T) {
	messages := []Message{
		{Role: "system", Content: "메시지의 시스템"},
		{Role: "user", Content: "질문"},
	}

	req := buildGeminiRequest("명시적 시스템", messages)

	if req.SystemInstruction == nil || req.SystemInstruction.Parts[0].Text != "명시적 시스템" {
		t.Fatalf("명시적 systemPrompt가 우선되지 않음: %+v", req.SystemInstruction)
	}
}

func TestBuildGeminiRequest_NoSystem(t *testing.T) {
	req := buildGeminiRequest("", []Message{{Role: "user", Content: "질문"}})
	if req.SystemInstruction != nil {
		t.Errorf("system이 없으면 SystemInstruction은 nil이어야 함")
	}
}

func TestCallGeminiAPI_RoundTrip(t *testing.T) {
	var gotBody GeminiRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if key := r.Header.Get("x-goog-api-key"); key != "test-key" {
			t.Errorf("x-goog-api-key 헤더 = %q, want test-key", key)
		}
		if key := r.URL.Query().Get("key"); key != "" {
			t.Errorf("API 키가 URL 쿼리에 노출됨: %q", key)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("요청 본문 디코드 실패: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"안녕하세요"}]}}]}`)
	}))
	defer srv.Close()

	orig := geminiEndpoint
	geminiEndpoint = func(string) string { return srv.URL }
	defer func() { geminiEndpoint = orig }()

	t.Setenv("GEMINI_API_KEY", "test-key")

	out, err := CallGeminiAPI(context.Background(), "시스템", []Message{
		{Role: "user", Content: "안녕"},
	})
	if err != nil {
		t.Fatalf("CallGeminiAPI 오류: %v", err)
	}
	if out != "안녕하세요" {
		t.Errorf("응답 = %q, want 안녕하세요", out)
	}
	if gotBody.SystemInstruction == nil || gotBody.SystemInstruction.Parts[0].Text != "시스템" {
		t.Errorf("서버가 받은 systemInstruction이 올바르지 않음: %+v", gotBody.SystemInstruction)
	}
}

func TestBuildGeminiRequest_StripsRouteTokens(t *testing.T) {
	messages := []Message{
		{Role: "user", Content: "요약해줘 [gemini]"},
		{Role: "assistant", Content: "네 [CLOUD] 알겠습니다"},
		{Role: "user", Content: "[gemini] 분석"},
	}

	req := buildGeminiRequest("", messages)

	if got := req.Contents[0].Parts[0].Text; got != "요약해줘" {
		t.Errorf("user content = %q, want 요약해줘", got)
	}
	if got := req.Contents[2].Parts[0].Text; got != "분석" {
		t.Errorf("선두 토큰 제거 실패: %q, want 분석", got)
	}
	for _, c := range req.Contents {
		low := strings.ToLower(c.Parts[0].Text)
		if strings.Contains(low, "[gemini]") || strings.Contains(low, "[cloud]") {
			t.Errorf("라우팅 토큰이 남아 있음: %q", c.Parts[0].Text)
		}
	}
}

func TestBuildGeminiRequest_StripsTokenFromSystem(t *testing.T) {
	req := buildGeminiRequest("도우미 [cloud]", []Message{{Role: "user", Content: "안녕"}})
	if req.SystemInstruction == nil || req.SystemInstruction.Parts[0].Text != "도우미" {
		t.Errorf("system 토큰 제거 실패: %+v", req.SystemInstruction)
	}
}

func TestGeminiModel(t *testing.T) {
	t.Setenv("GEMINI_MODEL", "")
	if got := geminiModel(); got != defaultGeminiModel {
		t.Errorf("기본 모델 = %q, want %q", got, defaultGeminiModel)
	}
	t.Setenv("GEMINI_MODEL", "gemini-2.0-flash")
	if got := geminiModel(); got != "gemini-2.0-flash" {
		t.Errorf("override 모델 = %q, want gemini-2.0-flash", got)
	}
}

func TestGeminiEndpoint_IncludesModel(t *testing.T) {
	url := geminiEndpoint("gemini-2.0-flash")
	if !strings.Contains(url, "/models/gemini-2.0-flash:generateContent") {
		t.Errorf("endpoint에 모델명이 포함되지 않음: %s", url)
	}
}

func TestCallGeminiAPI_MissingKey(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	if _, err := CallGeminiAPI(context.Background(), "", nil); err == nil {
		t.Fatal("키가 없으면 오류를 반환해야 함")
	}
}

func TestCallGeminiAPI_EmptyCandidates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"candidates":[]}`)
	}))
	defer srv.Close()

	orig := geminiEndpoint
	geminiEndpoint = func(string) string { return srv.URL }
	defer func() { geminiEndpoint = orig }()

	t.Setenv("GEMINI_API_KEY", "k")
	_, err := CallGeminiAPI(context.Background(), "", []Message{{Role: "user", Content: "x"}})
	if err == nil || !strings.Contains(err.Error(), "비어 있음") {
		t.Fatalf("빈 candidates에 대해 오류를 기대했으나: %v", err)
	}
}

func TestPullModel_StreamsProgress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/pull" {
			t.Errorf("path = %q, want /api/pull", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"status":"pulling","completed":1,"total":10}
{"status":"pulling","completed":5,"total":10}
{"status":"success"}
`)
	}))
	defer srv.Close()

	c := newTestClient()
	c.baseURL = srv.URL
	c.pullClient = srv.Client() // 목 서버로 요청 보내도록 교체

	var got []PullProgress
	if err := c.PullModel(context.Background(), "llama3.2", func(p PullProgress) {
		got = append(got, p)
	}); err != nil {
		t.Fatalf("PullModel() error = %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("onProgress 호출 횟수 = %d, want 3", len(got))
	}
	if got[len(got)-1].Status != "success" {
		t.Errorf("마지막 상태 = %q, want success", got[len(got)-1].Status)
	}
}

func TestPullModel_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, "bad request")
	}))
	defer srv.Close()

	c := newTestClient()
	c.baseURL = srv.URL
	c.pullClient = srv.Client()

	err := c.PullModel(context.Background(), "llama3.2", nil)
	if err == nil || !strings.Contains(err.Error(), "오류") {
		t.Fatalf("HTTP 오류 시 오류를 기대했으나: %v", err)
	}
}

// ─── Chat / ChatStream / ListModels / GetEmbeddings 왕복 ──────────────────────

func TestChat_RoundTrip(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	var gotModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("path = %q, want /api/chat", r.URL.Path)
		}
		var req ChatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("본문 디코드 실패: %v", err)
		}
		gotModel = req.Model
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"message":{"role":"assistant","content":"답변"}}`)
	}))
	defer srv.Close()

	c := newTestClient()
	c.baseURL = srv.URL
	c.httpClient = srv.Client()

	resp, err := c.Chat(context.Background(), ChatRequest{Model: "llama3.2", Messages: []Message{{Role: "user", Content: "안녕"}}})
	if err != nil {
		t.Fatalf("Chat() error = %v", err)
	}
	if resp.Message.Content != "답변" {
		t.Errorf("Content = %q, want 답변", resp.Message.Content)
	}
	if gotModel != "llama3.2" {
		t.Errorf("서버가 받은 model = %q, want llama3.2", gotModel)
	}
}

func TestChat_ServerError(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, "bad request")
	}))
	defer srv.Close()

	c := newTestClient()
	c.baseURL = srv.URL
	c.httpClient = srv.Client()

	if _, err := c.Chat(context.Background(), ChatRequest{Model: "m"}); err == nil {
		t.Fatal("서버 오류 시 Chat()이 오류를 반환해야 함")
	}
}

func TestChat_ResponseErrorField(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"error":"model not found"}`)
	}))
	defer srv.Close()

	c := newTestClient()
	c.baseURL = srv.URL
	c.httpClient = srv.Client()

	if _, err := c.Chat(context.Background(), ChatRequest{Model: "m"}); err == nil {
		t.Fatal("error 필드가 있으면 오류를 반환해야 함")
	}
}

func TestChatStream_MultipleChunks(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"message":{"role":"assistant","content":"안녕"}}
{"message":{"role":"assistant","content":"하세요"},"done":true}
`)
	}))
	defer srv.Close()

	c := newTestClient()
	c.baseURL = srv.URL
	c.httpClient = srv.Client()

	var got string
	if err := c.ChatStream(context.Background(), ChatRequest{Model: "llama3.2"}, func(chunk ChatStreamResponse) error {
		got += chunk.Message.Content
		return nil
	}); err != nil {
		t.Fatalf("ChatStream() error = %v", err)
	}
	if got != "안녕하세요" {
		t.Errorf("수신 내용 = %q, want 안녕하세요", got)
	}
}

func TestChatStream_ErrorChunk(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"error":"stream error"}`)
	}))
	defer srv.Close()

	c := newTestClient()
	c.baseURL = srv.URL
	c.httpClient = srv.Client()

	err := c.ChatStream(context.Background(), ChatRequest{Model: "m"}, func(ChatStreamResponse) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "stream error") {
		t.Fatalf("ChatStream() error = %v, want stream error 포함", err)
	}
}

func TestListModels_RoundTrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			t.Errorf("path = %q, want /api/tags", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"models":[{"name":"llama3.2","size":100},{"name":"qwen","size":200}]}`)
	}))
	defer srv.Close()

	c := newTestClient()
	c.baseURL = srv.URL
	c.httpClient = srv.Client()

	models, err := c.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels() error = %v", err)
	}
	if len(models) != 2 || models[0].Name != "llama3.2" || models[1].Name != "qwen" {
		t.Errorf("ListModels() = %+v", models)
	}
}

func TestGetEmbeddings_RoundTrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embeddings" {
			t.Errorf("path = %q, want /api/embeddings", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"embedding":[0.1,0.2,0.3]}`)
	}))
	defer srv.Close()

	c := newTestClient()
	c.baseURL = srv.URL
	c.httpClient = srv.Client()

	emb, err := c.GetEmbeddings(context.Background(), "nomic", "hello")
	if err != nil {
		t.Fatalf("GetEmbeddings() error = %v", err)
	}
	if len(emb) != 3 || emb[0] != 0.1 {
		t.Errorf("GetEmbeddings() = %v", emb)
	}
}

func TestGetEmbeddingsBatch_RoundTrip(t *testing.T) {
	var gotInput []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/embed" {
			t.Errorf("path = %q, want /api/embed", r.URL.Path)
		}
		var req struct {
			Model string   `json:"model"`
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("본문 디코드 실패: %v", err)
		}
		gotInput = req.Input
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"embeddings":[[0.1,0.2],[0.3,0.4]]}`)
	}))
	defer srv.Close()

	c := newTestClient()
	c.baseURL = srv.URL
	c.httpClient = srv.Client()

	vectors, err := c.GetEmbeddingsBatch(context.Background(), "nomic", []string{"a", "b"})
	if err != nil {
		t.Fatalf("GetEmbeddingsBatch() error = %v", err)
	}
	if len(vectors) != 2 || len(vectors[0]) != 2 || vectors[1][0] != 0.3 {
		t.Errorf("GetEmbeddingsBatch() = %v", vectors)
	}
	if len(gotInput) != 2 || gotInput[1] != "b" {
		t.Errorf("요청 input = %v, want [a b]", gotInput)
	}
}

func TestGetEmbeddingsBatch_EmptyInput(t *testing.T) {
	c := newTestClient()
	vectors, err := c.GetEmbeddingsBatch(context.Background(), "nomic", nil)
	if err != nil {
		t.Fatalf("빈 입력은 오류가 아니어야 합니다: %v", err)
	}
	if vectors != nil {
		t.Errorf("빈 입력 결과 = %v, want nil", vectors)
	}
}

func TestGetEmbeddingsBatch_CountMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"embeddings":[[0.1]]}`)
	}))
	defer srv.Close()

	c := newTestClient()
	c.baseURL = srv.URL
	c.httpClient = srv.Client()

	// 개수가 다르면 오류를 반환해야 순차 호출 폴백이 동작한다.
	if _, err := c.GetEmbeddingsBatch(context.Background(), "m", []string{"a", "b"}); err == nil {
		t.Fatal("개수 불일치는 오류여야 합니다")
	}
}

func TestGetEmbeddings_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, "unavailable")
	}))
	defer srv.Close()

	c := newTestClient()
	c.baseURL = srv.URL
	c.httpClient = srv.Client()

	if _, err := c.GetEmbeddings(context.Background(), "m", "p"); err == nil {
		t.Fatal("서버 오류 시 GetEmbeddings()가 오류를 반환해야 함")
	}
}

func TestLocalCallError(t *testing.T) {
	c := newTestClient()
	if err := c.localCallError(errors.New("boom"), nil); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("전송 오류가 그대로 반환되어야 함: %v", err)
	}

	body := io.NopCloser(strings.NewReader("  some body  "))
	resp := &http.Response{Body: body}
	if err := c.localCallError(nil, resp); err == nil || !strings.Contains(err.Error(), "some body") {
		t.Errorf("상태 코드 오류 시 본문이 포함되어야 함: %v", err)
	}
}

// ─── Gemini 강제/폴백 경로 ────────────────────────────────────────────────────

func geminiTestServer(t *testing.T, text string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"`+text+`"}]}}]}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestChat_ForceGemini(t *testing.T) {
	srv := geminiTestServer(t, "gemini답변")
	orig := geminiEndpoint
	geminiEndpoint = func(string) string { return srv.URL }
	defer func() { geminiEndpoint = orig }()
	t.Setenv("GEMINI_API_KEY", "k")

	c := newTestClient() // Ollama 서버 미지정 → 강제 Gemini라면 Ollama 호출 없이 성공해야 함
	resp, err := c.Chat(context.Background(), ChatRequest{
		Model:    "gemini",
		Messages: []Message{{Role: "user", Content: "hi"}},
	})
	if err != nil {
		t.Fatalf("Chat() error = %v", err)
	}
	if resp.Message.Content != "gemini답변" {
		t.Errorf("Content = %q, want gemini답변", resp.Message.Content)
	}
}

func TestChatStream_FallbackOnServerError(t *testing.T) {
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, "down")
	}))
	defer ollamaSrv.Close()

	gemSrv := geminiTestServer(t, "폴백답")
	orig := geminiEndpoint
	geminiEndpoint = func(string) string { return gemSrv.URL }
	defer func() { geminiEndpoint = orig }()
	t.Setenv("GEMINI_API_KEY", "k")

	c := newTestClient()
	c.baseURL = ollamaSrv.URL
	c.httpClient = ollamaSrv.Client()

	var got string
	err := c.ChatStream(context.Background(), ChatRequest{Model: "llama3.2"}, func(chunk ChatStreamResponse) error {
		got += chunk.Message.Content
		return nil
	})
	if err != nil {
		t.Fatalf("ChatStream() error = %v", err)
	}
	if got != "폴백답" {
		t.Errorf("폴백 수신 = %q, want 폴백답", got)
	}
}
