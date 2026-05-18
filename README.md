# ollama_client

Ollama로 서비스하는 sLLM을 로컬에서 다루기 위한 Go 기반 CLI 클라이언트다. 긴 컨텍스트 누적보다 **짧은 컨텍스트, 구조화된 도구 호출, 호스트 주도 제어**를 우선하는 방향으로 설계한다.

## 현재 포함된 기능

- Cobra 기반 CLI 골격
- 구조화 로깅과 전역 `--debug` 플래그
- 설정 파일 생성/조회
- Ollama `/api/chat` 스트리밍 호출
- 도구 런타임
  - 파일/디렉터리 조회
  - ripgrep 검색
  - 안전 가드가 있는 셸 실행
  - HTTP fetch
- JSON 기반 오케스트레이터 `run`
- 요약 메모리 + 컨텍스트 예산 관리
- 로컬 RAG 인덱싱/검색
- MCP 서버 목록/도구 조회와 도구 어댑터 기반 통합
- 세션 영속 저장과 조회
- 세션 이어하기/분기 실행
- 세션 리플레이와 벤치마크 내보내기
- 벤치마크/리플레이 실행
- 벤치마크 비교와 회귀 게이트
- 프롬프트 템플릿 프로파일
- 모델별 최적화 프로파일
- 도구 승인 정책
- 공통 오류 타입과 종료 코드 분류

## 빠른 시작

```bash
go run . config init
go run . --model llama3.2 chat "안녕"
go run . rag index .
go run . --model llama3.2 run "README.md 첫 줄을 읽고 그대로 답해"
```

## Makefile

자주 쓰는 작업은 아래처럼 실행할 수 있다.

```bash
make build
make test
make install
make uninstall
make clean
```

기본 설치 경로는 `/usr/local/bin`이고, 필요하면 아래처럼 바꿀 수 있다.

```bash
make install PREFIX="$HOME/.local"
make install DESTDIR=/tmp/pkgroot
```

## 설정 파일

기본 설정 경로:

```text
~/.config/ollama-client/config.json
```

예시:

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
  "rag_index_path": "/home/user/.config/ollama-client/rag-index.json",
  "session_dir": "/home/user/.config/ollama-client/sessions",
  "benchmark_dir": "/home/user/.config/ollama-client/benchmarks",
  "prompt_template_dir": "/home/user/.config/ollama-client/prompts",
  "prompt_profile": "default",
  "mcp_servers": {
    "docs": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "."]
    }
  }
}
```

## 주요 명령

```bash
go run . chat "단순 채팅"
go run . run "도구를 써서 현재 프로젝트 구조를 요약해"
go run . run --show-trace "도구 선택 과정을 같이 보고 싶어"
go run . run --session <session-id> "이전 맥락을 이어서 질문"
go run . run --session <session-id> --fork-session "같은 기록에서 새 분기 실행"
go run . rag index .
go run . rag search "orchestrator"
go run . session list
go run . session show <session-id>
go run . session fork <session-id>
go run . session replay <session-id>
go run . session export-benchmark <session-id> exported.json
go run . benchmark init bench.json
go run . --model llama3.2 benchmark run --file bench.json
go run . benchmark compare --file result1.json --file result2.json
go run . benchmark gate --file result.json --min-success-rate 1.0
go run . mcp list
go run . mcp tools --server docs
go run . mcp health --server docs
go run . config profile --model gemma4:e4b
go run . version
```

## 프롬프트 템플릿

기본적으로 내장 템플릿을 사용하고, `prompt_template_dir`에 아래 파일을 두면 프로파일별로 덮어쓸 수 있다.

```text
default.chat_system.txt
default.orchestrator_system.txt
default.orchestrator_rules.txt
```

`prompt_profile`을 바꾸면 같은 규칙으로 다른 프로파일 파일을 읽는다.

## 모델 프로파일

기본값은 `model_profile: "auto"`이며 현재는 `gemma`, `qwen` 프로파일을 자동 적용한다.

- `gemma`: 더 긴 타임아웃, 더 많은 단계 수, `gemma` 프롬프트 프로파일 우선
- `qwen`: `qwen` 프롬프트 프로파일 우선
- `manual`: 자동 적용 비활성화

적용 결과는 아래로 확인할 수 있다.

```bash
go run . config profile --model gemma4:e4b
```

## 도구 승인 정책

각 도구군은 아래 정책을 가진다.

- `allow`: 바로 실행
- `confirm`: 현재 구현에서는 승인 필요 오류 반환
- `deny`: 실행 차단

설정 키:

```json
{
  "shell_policy": "allow",
  "http_policy": "allow",
  "mcp_policy": "allow"
}
```

## 예제 파일 생성

설정과 함께 예제 프롬프트/벤치마크를 만들려면:

```bash
go run . config init --with-examples
```

## 디버그 로그

`--debug`를 주면 stderr로 상세 로그를 출력한다.

```bash
go run . --debug --model llama3.2 chat "테스트"
```

로그에는 trace id, 요청 크기, 오케스트레이터 단계 수, 도구 실행 시간, 결과 크기, 설정 경로 같은 디버깅 정보가 포함된다.

## 출력 UX

- `chat`은 첫 토큰 전까지 stderr에 대기 스피너를 표시한다.
- `run`은 도구 실행/RAG/최종 응답 생성 중 상태를 stderr에 표시하고, 최종 답변은 stdout으로 스트리밍한다.
- `--show-trace` 또는 `--show-thinking`을 주면 내부 chain-of-thought 원문 대신 **호스트 요약 trace**를 stderr에 출력한다.

파이프/리다이렉션 환경이나 `--debug` 사용 시에는 동적 스피너를 자동으로 끈다.
