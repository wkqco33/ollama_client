# 프로젝트 개발 가이드

이 문서는 이 저장소에서 작업하는 모든 AI 에이전트가 공유하는 개발 규칙입니다.
코드 변경 전 반드시 숙지하고, 기존 패턴에 맞춰 일관성 있게 작업하세요.

## 프로젝트 개요

- **설명**: Ollama 로컬 LLM을 활용한 CLI 클라이언트(`ollac`). 채팅/파이프 필터/에이전트/일괄 처리/RAG/MCP 등 제공.
- **언어**: Go (go 1.26.3), 표준 라이브러리 중심. 외부 의존성 최소화.
- **CLI 프레임워크**: `github.com/wkqco33/wcli` (cobra 아님).
- **명령어 실행**: `main.go` → `cmd.Execute()`.

## 디렉터리 구조

```
main.go              # 진입점: os.Exit(cmd.Execute())
cmd/                 # wcli 커맨드 정의 + 순수 헬퍼. 얇게 유지.
internal/
  app/               # 런타임 컨텍스트 (Runtime)
  apperrors/         # 통일된 에러 타입(Kind/Op/Message/Err)
  config/            # 설정 로드/저장/기본값
  logging/           # slog 로거
  memory/            # 에이전트 대화 메모리 관리
  mcp/               # MCP 서버 클라이언트(stdio/SSE) + Manager
  modelprofile/      # 모델별 자동 설정 프로파일
  ollama/            # Ollama HTTP 클라이언트 (+ Gemini 폴백)
  orchestrator/      # 에이전트 루프(도구 호출/재시도/RAG 연동)
  prompt/            # 프롬프트 로드/트리머
  rag/               # 로컬 RAG 인덱스
  session/           # 세션 저장(JSONL 메시지 + 인덱스)
  summarizer/        # 도구 결과 요약
  tools/             # 내장 도구 레지스트리
  ui/                # 터미널 출력/스피너/사용자 상호작용
```

## 개발 원칙

- **함수형 + 데이터 중심**: 불필요한 객체지향 추상화나 계층은 지양. 간단한 함수와 데이터 스키마로 표현.
- **성능 최우선**: 성능을 희생하면서까지 복잡한 설계는 하지 않는다.
- **에러는 `apperrors`로 통일**: 모든 에러는 `apperrors.New(kind, op, msg, err)` 형태로 감싼다. `kind`는 `KindUsage/Config/IO/Model/Tool/Internal`. 사용자 메시지는 `apperrors.UserMessage`, 종료 코드는 `apperrors.ExitCode`.
- **로깅**: 표준 `log/slog`. `runtime.Logger.Debug/Warn/Error`를 사용. 시크릿(API 키 등)은 로그에 남기지 않는다.

## 테스트 (TDD)

- **검증용 테스트**: 코드 검증 목적으로 작성한다. 테스트는 빠르고 독립적이어야 한다.
- **표준 도구**: `go test ./...` (빌드/테스트), `go vet ./...`, `task test`(race), `task test-cover`(커버리지 게이트).

### 테스트 작성 규칙

1. **구체 타입 대신 인터페이스에 의존**: `cmd.ModelClient`, `orchestrator.ModelClient`, `mcp.mcpClient`, `ui.Interactor`, `tools.Tool` 등.
   - 프로덕션 구현(`*ollama.Client`, `*ui.Terminal`)을 직접 받는 함수는 테스트하기 어렵다. 인터페이스로 추출해 페이크로 교체한다.
   - 신규 함수가 이런 기능을 쓰면 먼저 인터페이스/헬퍼를 검토하라.
2. **`io.Writer` 주입**: 출력은 `ui.Terminal`을 통해 버퍼로 검증.
3. **환경변수/홈 경로 직접 접근 금지**: `os.Getenv`, `os.UserHomeDir` 직접 읽는 대신 생성자에서 주입하거나 필드로 받는다. 예: `Client.SetGeminiAPIKey`, `Manager.claudeConfigPaths`.
4. **`time.Sleep` 주입**: 재시도 대기 등은 테스트에서 0으로 주입 가능해야 한다. 예: `Agent.retryDelay`.
5. **전역 가변 상태 금지**: `cmd`의 옵션은 전역 `var` 대신 커맨드 생성자 인자로 주입한다. 예: `newRootCmd(opts)`.
6. **테스트 파일 배치**: 테스트는 프로덕션 코드와 같은 패키지(`package xxx`)에 둔다. 표준 `testing` 사용.

## 커버리지 게이트

`task test-cover-gate-pkg`가 핵심 도메인 패키지별 최소 커버리지를 검사한다
(`task test-cover-gate`는 전체 커버리지 45%를 검사한다):

| 패키지 | 최소 | 패키지 | 최소 |
| --- | --- | --- | --- |
| `./cmd` | 33% | `internal/ollama` | 73% |
| `internal/orchestrator` | 45% | `internal/rag` | 86% |
| `internal/prompt` | 80% | `internal/session` | 68% |
| `internal/config` | 65% | `internal/tools` | 55% |
| `internal/memory` | 50% | `internal/summarizer` | 70% |
| `internal/logging` | 83% | `internal/app` | 95% |
| `internal/apperrors` | 90% | `internal/modelprofile` | 85% |
| `internal/mcp` | 22% | `internal/ui` | 35% |

- 임계값과 패키지 목록은 **`scripts/check-coverage.sh` 한 곳**에만 있다. `Taskfile.yml`과
  `.github/workflows/test.yml`은 그 스크립트를 호출하므로, 임계값 변경 시 스크립트만 수정하면 된다.
- 임계값은 **CI(Linux)와 로컬(macOS) 실측값 중 낮은 값**보다 3~5%p 낮게 잡는다.
  커버리지는 플랫폼에 따라 수 %p 달라지므로(예: orchestrator 49.9% vs 54.0%), 한쪽만 보고 올리면 CI가 깨진다.
- 임계값을 올릴 때는 CI 실행 결과를 확인한 뒤 올린다. 근거 없이 내리지 않는다.
- 커버리지를 측정하지 못한 패키지는 통과가 아니라 **실패**로 처리한다.

## 빌드/테스트 명령

```bash
task build            # ./build/ollac 빌드
task test             # go test -race ./...
task test-cover       # 커버리지 리포트 + 전체/패키지별 게이트
task fmt              # gofmt 적용
task vet              # go vet ./...
task lint             # golangci-lint (.golangci.yml)
task run              # go run .
```

## 커밋 컨벤션

- 형식: `type(scope): 설명`
- type: `feat`, `fix`, `refactor`, `test`, `docs`, `chore`, `perf`, `security`
- 예: `feat(orchestrator): X 추가`, `test(cmd): 헬퍼 테스트 확충`, `refactor(cmd): cobra → wcli 전환`
- 본문(바디)은 필요한 경우 한국어로 간결히.

## 문서

- README.md, CHANGELOG.md, 이 가이드 포함 모든 문서는 **한국어**로 작성한다.
- 커밋 시 변경사항이 주요 기능이라면 CHANGELOG.md도 갱신한다.

## 개발 완료 시 반드시 실행

1. `go build ./...`
2. `go vet ./...`
3. `go test -race ./...`
4. `task test-cover-gate-pkg` (패키지별 커버리지 게이트 통과 확인)
5. `task lint` (golangci-lint 통과 확인)
6. 위 다섯 단계가 모두 통과해야 완료로 간주한다.

## CLI 규약

CLI 계층을 수정할 때 지킬 규칙이다.

- **전역 플래그 위치**: `--config`, `--model`, `--yes` 등 전역 플래그는 서브커맨드 앞뒤 어디에나 올 수 있어야 한다.
  `cmd/argv.go`의 `normalizeArgs`가 서브커맨드 앞의 전역 플래그를 뒤로 옮긴다. 전역 플래그를 추가하면
  `globalFlagSpecs`가 루트 persistent 플래그에서 자동 인식하므로 별도 목록을 관리하지 않아도 된다.
- **알 수 없는 명령**: `cmd/help.go`의 `commandRegistry.validate`가 사용법 오류(종료 코드 2)로 실패시킨다.
  커맨드를 추가하면 반드시 `registry.register`로 등록해야 도움말 경로와 검증이 함께 적용된다.
- **도움말**: `registry.register`가 전체 실행 경로·예시·문서/이슈 링크를 자동으로 넣는다. 예시는 `helpExamples`에 추가한다.
- **종료 코드**: 0 성공, 1 내부 오류, 2 사용법 오류, 3 설정 오류, 4 IO 오류, 5 모델 오류, 6 도구 오류 (`internal/apperrors`).
- **출력 분리**: 결과는 stdout, 진행·상태·오류·thinking은 stderr. 목록형 명령은 `--json`으로 기계 판독 출력을 제공한다.
- **대화형 입력**: 프롬프트는 TTY에서만 띄운다. `ui.Terminal.SetAutoConfirm`(`--yes`), `SetNoInput`(`--no-input`),
  `SetInput`으로 주입하고, 비TTY·`--no-input`에서는 `KindUsage` 오류로 안내한다.
- **색상**: `--no-color` 또는 `TERM=dumb`이면 ANSI를 끈다(`rich.NoColor`).
