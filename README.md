# ollama-client

Ollama로 서비스하는 sLLM을 로컬에서 다루기 위한 Go 기반 CLI 클라이언트.  
긴 컨텍스트 누적보다 **짧은 컨텍스트, 구조화된 도구 호출, 호스트 주도 제어**를 우선하는 방향으로 설계했다.

## 기능

- **채팅** — 스트리밍 단발성 및 인터랙티브 REPL
- **파이프 필터** — stdin 텍스트를 LLM으로 변환해 stdout으로 출력
- **셸 명령어 생성** — 자연어 설명으로 실행 가능한 셸 명령어 생성
- **커밋 메시지 생성** — git diff 분석 후 커밋 메시지 자동 작성
- **코드 설명** — 파일이나 에러를 받아 설명 생성
- **파일 변환** — 파일 내용을 LLM으로 변환해 덮어쓰기
- **코드 리뷰** — diff나 파일을 받아 리뷰 코멘트 생성
- **일괄 처리** — 여러 프롬프트를 파일로 순서대로 실행
- **프리셋** — 자주 쓰는 시스템 프롬프트를 이름으로 저장/재사용
- **에이전트** — 파일/검색/셸/HTTP 도구와 RAG를 활용한 멀티스텝 실행
- **하이브리드 RAG** — 로컬 디렉터리 인덱싱, 키워드 + 코사인 유사도 벡터 하이브리드 검색, 질의 응답 및 자동 모델 다운로드
- **동적 트리머 (Trimmer)** — 대화 버젯 초과 시 중요 앞뒤 맥락만 유지하고 중간을 절삭하는 컨텍스트 최적화
- **하이브리드 라우팅** — 로컬 Ollama 실패 시 혹은 특정 규칙(`[gemini]` 본문 키워드 등) 감지 시 클라우드 Gemini API로 자동 폴백
- **세션** — 대화 영속 저장, 분기, 재생
- **MCP** — MCP 서버 도구 통합 (stdio / SSE)
- **모델 관리 및 벤치마크** — 로컬 모델 목록 조회, TTFT & TPS 벤치마크 성능 프로파일러 기능 제공
- **설정 관리** — JSON 설정 파일 조회 및 업데이트

## 설치

```bash
make install              # /usr/local/bin 에 설치
make install PREFIX="$HOME/.local"   # 경로 지정
```

바이너리를 직접 빌드하려면:

```bash
make build   # ./build/ollama-client
```

## 빠른 시작

```bash
# 설정 초기화
ollama-client config init

# 모델 설정 후 채팅
ollama-client config set model llama3.2
ollama-client chat "안녕"

# 파이프로 텍스트 변환
cat error.log | ollama-client pipe "Find the root cause"

# 셸 명령어 생성
ollama-client gen "find all Go files modified in the last 24 hours"

# 프로젝트 인덱싱 후 에이전트 실행
ollama-client rag index .
ollama-client run "이 프로젝트 구조를 요약해"
```

---

## 명령어 레퍼런스

### `chat` — 채팅

```bash
ollama-client chat "질문"                          # 단발성
ollama-client chat                                  # 인터랙티브 REPL
echo "질문" | ollama-client chat                    # stdin 입력
ollama-client chat --session <id> "이어서 질문"     # 세션 이어하기
ollama-client chat --system "역할 지정" "질문"      # 시스템 프롬프트 오버라이드
```

옵션:

| 플래그 | 설명 |
|--------|------|
| `--format json` | 응답을 JSON 형식으로 반환하도록 모델에 지시 |
| `--schema <path>` | 지정한 JSON Schema 파일 경로 규격으로 출력을 완벽히 강제화 |

REPL에서 사용 가능한 슬래시 명령어:

| 명령어 | 설명 |
|--------|------|
| `/help` | 도움말 |
| `/clear` | 컨텍스트 초기화 |
| `/model <이름>` | 모델 전환 |
| `/profile <이름>` | 프롬프트 프로파일 전환 |

---

### `pipe` — stdin 텍스트 필터

stdin으로 받은 텍스트를 LLM이 변환해 stdout으로 출력한다. 도구/세션/RAG 없이 순수 텍스트 변환에 집중한다.

```bash
cat data.txt | ollama-client pipe "Extract timestamps to JSON"
curl -s https://api.example.com/logs | ollama-client pipe "Summarize errors by category"
journalctl -xe | tail -50 | ollama-client pipe "Find the root cause of this failure"
```

옵션:

| 플래그 | 설명 |
|--------|------|
| `--system <text>` | 시스템 프롬프트 오버라이드 |

---

### `commit` — 커밋 메시지 생성

```bash
ollama-client commit                        # git diff --staged 자동 실행
git diff HEAD~1 | ollama-client commit      # 파이프로 diff 전달
ollama-client commit --commit               # 생성된 메시지로 git commit 실행 (확인 후)
```

| 플래그 | 설명 |
|--------|------|
| `--commit` | 생성된 메시지로 `git commit` 실행 (확인 후) |

---

### `explain` — 코드/에러 설명

```bash
cat crash.log | ollama-client explain
ollama-client explain ./internal/orchestrator/agent.go
ollama-client explain --lang Korean ./main.go
```

| 플래그 | 설명 |
|--------|------|
| `--lang <언어>` | 응답 언어 지정 (예: Korean, English) |

---

### `rewrite` — 파일 직접 변환

파일을 읽고 변환한 뒤 덮어쓴다. 에이전트 루프 없이 단순 변환에 최적화돼 소형 모델에 적합하다.

```bash
ollama-client rewrite main.go "변수명을 스네이크 케이스로 변환해"
ollama-client rewrite config.json "모든 string 값을 빈 문자열로 초기화해"
ollama-client rewrite --dry-run main.go "포맷 정리해"   # 파일은 건드리지 않고 출력만
```

| 플래그 | 설명 |
|--------|------|
| `--dry-run` | 파일을 덮어쓰지 않고 변환 결과를 stdout으로 출력 |

---

### `review` — 코드 리뷰

```bash
git diff HEAD~1 | ollama-client review
ollama-client review ./new_feature.go
ollama-client review --focus security ./auth.go
git diff --staged | ollama-client review --focus performance
```

| 플래그 | 설명 |
|--------|------|
| `--focus <영역>` | `all`(기본값) \| `security` \| `performance` \| `style` |

---

### `batch` — 일괄 처리

로컬이라 API 비용/레이트 리밋 없이 여러 프롬프트를 파일로 순서대로 실행한다.

```bash
# prompts.txt: 한 줄 = 한 프롬프트 (# 으로 시작하는 줄은 무시)
ollama-client batch prompts.txt

# JSON 문자열 배열
ollama-client batch --json queries.json

# 각 줄을 pipe처럼 처리 (각 줄 = 입력 텍스트, instruction은 동일하게 적용)
ollama-client batch --pipe-each "JSON으로 변환해" data.txt
```

| 플래그 | 설명 |
|--------|------|
| `--json` | 입력 파일을 JSON 문자열 배열로 파싱 |
| `--pipe-each <instruction>` | 각 줄을 pipe 명령처럼 처리 |
| `--sep <구분자>` | 응답 사이 구분자 (기본값: `---`) |

---

### `preset` — 프롬프트 프리셋

자주 쓰는 시스템 프롬프트를 이름으로 저장해 `pipe`에서 재사용한다.

```bash
ollama-client preset save log-analyzer "You are a log analysis expert. Identify errors and root causes."
ollama-client preset save translator "Translate the given text to Korean. Output only the translation."

ollama-client preset list
ollama-client preset show log-analyzer
ollama-client preset delete log-analyzer

# pipe에서 사용
cat app.log | ollama-client pipe --preset log-analyzer "분석해"
curl -s api/data | ollama-client pipe --preset translator "번역해"
```

---

### `gen` — 셸 명령어 생성기

자연어로 원하는 동작을 설명하면 실행 가능한 셸 명령어를 출력한다.  
명령어만 출력하고 설명은 붙이지 않는다.

```bash
ollama-client gen "find all Go files modified in the last 24 hours"
ollama-client gen "list the 5 largest files in current directory"
ollama-client gen "count lines of code excluding vendor and node_modules"

# 확인 후 즉시 실행
ollama-client gen --exec "show disk usage grouped by top-level directory"
```

stdin에 컨텍스트가 있으면 자동으로 포함된다:

```bash
cat Makefile | ollama-client gen "add a lint target similar to the existing test target"
```

옵션:

| 플래그 | 설명 |
|--------|------|
| `--exec` | 생성된 명령어를 확인 후 즉시 실행 |
| `--shell <이름>` | 실행할 셸 (기본값: `bash`) |

---

### `run` — 에이전트

파일, 검색, 셸, HTTP 도구와 RAG를 활용한 멀티스텝 에이전트 실행.  
JSON 기반 오케스트레이터가 최대 `max_steps`번 도구를 실행하며 최종 답변을 낸다.

```bash
ollama-client run "이 프로젝트의 의존성을 package.json에서 읽어서 요약해"
ollama-client run --show-trace "도구 선택 과정을 보고 싶어"
ollama-client run --session <id> "이전 맥락을 이어서 질문"
ollama-client run --session <id> --fork-session "같은 기록에서 새 분기"
ollama-client run --dry-run "도구를 실행하지 않고 계획만 확인"
echo "분석할 내용" | ollama-client run "이 텍스트를 분석해"
```

내장 도구:

| 도구 | 설명 |
|------|------|
| `file_read` | 파일 및 디렉터리 읽기 |
| `file_write` | 파일 생성/덮어쓰기 |
| `file_edit` | 파일 내 텍스트 치환 |
| `file_find` | glob 패턴 파일 검색 |
| `grep_search` | ripgrep 기반 코드 검색 |
| `shell_run` | bash 명령어 실행 |
| `http_fetch` | HTTP GET 요청 |

---

### `rag` — 로컬 RAG

#### 인덱싱

```bash
ollama-client rag index .          # 현재 디렉터리
ollama-client rag index ./src      # 특정 경로
```

기본 설정된 임베딩 모델(기본값: `nomic-embed-text`)을 사용하여 의미 벡터를 추출하며, 증분 업데이트 방식으로 변경된 파일만 재인덱싱합니다.
인덱싱 시작 시 로컬 환경에 해당 임베딩 모델이 없는 경우, 터미널에서 다운로드 의사를 확인하거나 수동 설치(`ollama pull nomic-embed-text`) 방법을 안내합니다.

#### 키워드 검색

```bash
ollama-client rag search "orchestrator"   # JSON 형태로 매칭 청크 출력
```

#### 질의 응답

인덱스에서 관련 코드/문서를 찾아 컨텍스트로 삼아 LLM이 답변한다.

```bash
ollama-client rag query "How is the ollama client initialized?"
ollama-client rag query "Where is error handling defined?"

# 인덱스가 없으면 현재 디렉터리를 자동으로 인덱싱
ollama-client rag query --auto-index "What tools are registered by default?"
```

옵션:

| 플래그 | 설명 |
|--------|------|
| `--auto-index` | 인덱스 없으면 현재 디렉터리 자동 인덱싱 |
| `--top <N>` | 검색 결과 개수 (기본값: 5) |

---

### `session` — 세션 관리

```bash
ollama-client session list                           # 최근 세션 목록
ollama-client session show <id>                      # 세션 상세 조회
ollama-client session fork <id>                      # 세션 분기
ollama-client session replay <id>                    # 세션 재생
```

---

### `config` — 설정 관리

```bash
ollama-client config init                   # 기본 설정 파일 생성
ollama-client config init --with-examples   # 예제 프롬프트 포함 생성
ollama-client config show                   # 현재 설정 출력
ollama-client config set model llama3.2     # 값 업데이트
ollama-client config profile --model gemma4:e4b   # 모델 프로파일 적용 결과 확인
```

---

### `mcp` — MCP 서버

```bash
ollama-client mcp list                  # 설정된 서버 목록
ollama-client mcp tools --server docs  # 서버별 도구 목록
ollama-client mcp health --server docs # 연결 상태 확인
```

---

### `model` — 모델 관리 및 벤치마크

```bash
ollama-client model list        # 로컬에 설치된 모델 목록
ollama-client model benchmark   # 로컬 하드웨어에서 모델의 TTFT 및 TPS 속도 성능 측정
```

---

## 설정 파일

기본 경로: `~/.config/ollama-client/config.json`

```json
{
  "host": "http://127.0.0.1:11434",
  "model": "llama3.2",
  "model_profile": "auto",
  "debug": false,
  "request_timeout_seconds": 120,
  "max_steps": 6,
  "context_char_budget": 12000,
  "tool_max_output_bytes": 12000,
  "shell_enabled": true,
  "shell_policy": "allow",
  "http_policy": "allow",
  "mcp_policy": "allow",
  "rag_index_path": "~/.config/ollama-client/rag-index.json",
  "rag_embedding_model": "nomic-embed-text",
  "session_dir": "~/.config/ollama-client/sessions",
  "prompt_template_dir": "~/.config/ollama-client/prompts",
  "prompt_profile": "default",
  "mcp_servers": {
    "docs": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "."]
    }
  }
}
```

---

## 모델 프로파일

`model_profile: "auto"` (기본값)로 설정하면 모델 이름에 따라 파라미터를 자동 조정한다.

| 프로파일 | 적용 대상 | 주요 변경 |
|----------|-----------|-----------|
| `auto` | gemma, qwen 자동 감지 | 각 모델 최적값 적용 |
| `small` | 2B 이하 소형 모델 | MaxSteps 축소, RAG 비활성화, 낮은 temperature |
| `manual` | — | 자동 적용 없음 |

---

## 도구 승인 정책

`run` 명령에서 도구군별로 실행 정책을 지정할 수 있다.

| 정책 | 동작 |
|------|------|
| `allow` | 즉시 실행 |
| `confirm` | 실행 전 확인 요청 |
| `deny` | 실행 차단 |

```json
{
  "shell_policy": "confirm",
  "http_policy": "allow",
  "mcp_policy": "allow"
}
```

---

## 프롬프트 템플릿

`prompt_template_dir`에 아래 파일을 두면 내장 템플릿을 덮어쓴다.

```
default.chat_system.txt
default.orchestrator_system.txt
default.orchestrator_rules.txt
```

`prompt_profile`을 바꾸면 같은 규칙으로 다른 프로파일 파일을 읽는다 (예: `small.orchestrator_system.txt`).

---

## AGENT.md — 전역 시스템 프롬프트

`~/.config/ollama-client/AGENT.md` 파일을 생성하면 모든 명령어의 시스템 프롬프트 앞에 자동으로 주입된다.  
프로젝트 컨텍스트, 언어 설정, 코딩 규칙 등 반복적으로 전달해야 하는 내용을 한 곳에 관리할 수 있다.

```markdown
# AGENT.md 예시
이 프로젝트는 Go로 작성된 임베디드 로봇 제어 시스템이다.
- 메모리 안전성을 항상 최우선으로 고려하라
- GPIO 핀 번호는 BCM 기준이다
- 코드 설명과 커밋 메시지는 한국어로 작성하라
```

파일이 없거나 비어 있으면 기존 동작 그대로 작동한다.  
적용 대상: `chat`, `run`, `pipe`, `gen`, `commit`, `explain`, `rewrite`, `review`, `batch`, `rag query`

---

## 출력 UX

- 상태 스피너와 에러는 **stderr**, 최종 응답은 **stdout** — 파이프 연결에 안전하다.
- 파이프/리다이렉션 환경에서는 스피너를 자동으로 끈다.
- `--show-trace` / `--show-thinking` — chain-of-thought 대신 호스트 요약 trace를 stderr에 출력한다.
- `--think` / `--no-think` — 모델의 thinking 모드를 강제 켜거나 끈다.
- `--debug` — stderr에 trace id, 요청 크기, 도구 실행 시간 등 상세 로그를 출력한다.

---

## 로컬-클라우드 하이브리드 라우팅 & 컨텍스트 최적화

### 1. 하이브리드 라우팅 (Gemini API 연동)
환경변수 `GEMINI_API_KEY`가 감지되면, 로컬 Ollama 모델 호출이 불가능한 상태(네트워크 오류, 하드웨어 OOM 등)일 때 클라우드 Gemini API(`gemini-1.5-flash`)로 자동 우회(Fallback) 처리하여 연속성을 지킵니다.
또한, 프롬프트 끝에 `[gemini]`나 `[cloud]`라는 키워드를 포함시키거나, `--model gemini` 또는 `--model cloud`를 주입하면 로컬 단계를 건너뛰고 Gemini API를 즉시 사용합니다.

### 2. 컨텍스트 압축 및 동적 트리밍 (Context Trimmer)
로컬 sLLM의 적은 컨텍스트 윈도우 한계를 완화하기 위해 작동합니다. 
설정된 `context_char_budget` 캐릭터 제한을 넘으면, 긴 대화 로그나 도구 실행 결과(수십 KB의 소스 코드 조회 등)의 중요 앞뒤 맥락 정보(처음 정보 및 마지막 에러 라인) 위주로 본문 중간을 `... [중략: X자 축소됨] ...` 형태로 자동 절삭합니다. 이를 통해 맥락의 단절 없이 안정적인 오케스트레이션 루프를 유지합니다.
