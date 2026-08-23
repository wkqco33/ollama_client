package ollama

import (
	"context"
	"encoding/json"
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
		if key := r.URL.Query().Get("key"); key != "test-key" {
			t.Errorf("쿼리 key = %q, want test-key", key)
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
