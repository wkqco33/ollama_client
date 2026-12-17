# Project Development Guide

This document holds the development rules shared by every AI agent working in this repository. Read it before changing code and follow existing patterns for consistency.

## Project overview

- **Description**: a CLI client (`ollac`) for a local Ollama LLM. Provides chat, pipe filters, agents, batch processing, RAG, MCP, and more.
- **Language**: Go (go 1.26.3), standard library first, minimal external dependencies.
- **CLI framework**: `github.com/wkqco33/wcli` (not cobra).
- **Command execution**: `main.go` → `cmd.Execute()`.

## Directory structure

```
main.go              # entry point: os.Exit(cmd.Execute())
cmd/                 # wcli command definitions + pure helpers. Keep thin.
internal/
  app/               # runtime context (Runtime)
  apperrors/         # unified error type (Kind/Op/Message/Err)
  config/            # config load/save/defaults
  logging/           # slog logger
  memory/            # agent conversation memory management
  mcp/               # MCP server client (stdio/SSE) + Manager
  modelprofile/      # per-model automatic setting profiles
  ollama/            # Ollama HTTP client (+ Gemini fallback)
  orchestrator/      # agent loop (tool calls/retries/RAG integration)
  prompt/            # prompt loading/trimming
  rag/               # local RAG index
  session/           # session storage (JSONL messages + index)
  summarizer/        # tool result summarization
  tools/             # built-in tool registry
  ui/                # terminal output/spinner/user interaction
```

## Development principles

- **Performance first**: no complex design at the cost of performance.
- **Errors go through `apperrors`**: wrap every error as `apperrors.New(kind, op, msg, err)`. `kind` is one of `KindUsage/Config/IO/Model/Tool/Internal`. User messages come from `apperrors.UserMessage`, exit codes from `apperrors.ExitCode`.
- **Logging**: standard `log/slog`. Use `runtime.Logger.Debug/Warn/Error`. Never log secrets (API keys, etc.).

## Testing (TDD)

- **Verification tests**: written to verify code. Tests must be fast and independent.
- **Standard tools**: `go test ./...` (build/test), `go vet ./...`, `task test` (race), `task test-cover` (coverage gate).

### Test authoring rules

1. **Depend on interfaces, not concrete types**: `cmd.ModelClient`, `orchestrator.ModelClient`, `mcp.mcpClient`, `ui.Interactor`, `tools.Tool`, etc.
   - Functions taking production implementations (`*ollama.Client`, `*ui.Terminal`) are hard to test. Extract an interface so tests can substitute fakes.
   - When a new function uses such a capability, review the interface/helper first.
2. **Inject `io.Writer`**: verify output against a buffer through `ui.Terminal`.
3. **No direct env var/home path access**: instead of calling `os.Getenv` and `os.UserHomeDir` directly, inject via a constructor or field. Examples: `Client.SetGeminiAPIKey`, `Manager.claudeConfigPaths`.
4. **Inject `time.Sleep`**: waits such as retry delays must be injectable as 0 in tests. Example: `Agent.retryDelay`.
5. **No global mutable state**: pass `cmd` options as command constructor arguments instead of package-level `var`s. Example: `newRootCmd(opts)`.
6. **Test file placement**: keep tests in the same package as production code (`package xxx`). Use the standard `testing` package.

## Coverage gates

`task test-cover-gate-pkg` checks the minimum coverage for each core domain package
(`task test-cover-gate` checks the overall 45% threshold):

| Package | Min | Package | Min |
| --- | --- | --- | --- |
| `./cmd` | 33% | `internal/ollama` | 73% |
| `internal/orchestrator` | 45% | `internal/rag` | 86% |
| `internal/prompt` | 80% | `internal/session` | 68% |
| `internal/config` | 65% | `internal/tools` | 55% |
| `internal/memory` | 50% | `internal/summarizer` | 70% |
| `internal/logging` | 83% | `internal/app` | 95% |
| `internal/apperrors` | 90% | `internal/modelprofile` | 85% |
| `internal/mcp` | 22% | `internal/ui` | 35% |

- Thresholds and the package list live in **one place only: `scripts/check-coverage.sh`**. `Taskfile.yml` and
  `.github/workflows/test.yml` call that script, so changing a threshold only requires editing the script.
- Thresholds are set 3–5 percentage points below the lower of the measured CI (Linux) and local (macOS) values.
  Coverage varies by a few percentage points across platforms (e.g. orchestrator 49.9% vs 54.0%), so raising a
  threshold from one platform's numbers breaks CI.
- Raise a threshold only after checking a CI run. Never lower one without evidence.
- A package whose coverage cannot be measured counts as **failed**, not passed.

## Build/test commands

```bash
task build            # build ./build/ollac
task test             # go test -race ./...
task test-cover       # coverage report + overall/per-package gates
task fmt              # apply gofmt
task vet              # go vet ./...
task lint             # golangci-lint (.golangci.yml)
task run              # go run .
```

## Commit conventions

- Format: `type(scope): description`
- types: `feat`, `fix`, `refactor`, `test`, `docs`, `chore`, `perf`, `security`
- Examples: `feat(orchestrator): X 추가`, `test(cmd): 헬퍼 테스트 확충`, `refactor(cmd): cobra → wcli 전환`
- Keep the body concise and in Korean when needed.

## Documentation

- README.md, CHANGELOG.md, and all user-facing docs are written in **Korean**.
- When committing a major feature, update CHANGELOG.md as well.

## Always run before finishing

1. `go build ./...`
2. `go vet ./...`
3. `go test -race ./...`
4. `task test-cover-gate-pkg` (confirm per-package coverage gates pass)
5. `task lint` (confirm golangci-lint passes)
6. All five steps must pass for the work to count as complete.

## CLI conventions

Rules for modifying the CLI layer.

- **Global flag position**: global flags such as `--config`, `--model`, and `--yes` must work before or after the
  subcommand. `normalizeArgs` in `cmd/argv.go` moves global flags placed before the subcommand to the end. New
  global flags are recognized automatically by `globalFlagSpecs` from the root persistent flags, so no separate
  list needs maintenance.
- **Unknown commands**: `commandRegistry.validate` in `cmd/help.go` fails them as a usage error (exit code 2).
  Every new command must be registered with `registry.register` so help routes and validation both apply.
- **Help**: `registry.register` automatically adds the full invocation path, examples, and docs/issue links. Add
  examples to `helpExamples`.
- **Exit codes**: 0 success, 1 internal error, 2 usage error, 3 config error, 4 IO error, 5 model error, 6 tool
  error (`internal/apperrors`).
- **Output separation**: results to stdout; progress, status, errors, and thinking to stderr. List-style commands
  provide machine-readable output via `--json`.
- **Interactive input**: show prompts on TTYs only. Inject through `ui.Terminal.SetAutoConfirm` (`--yes`),
  `SetNoInput` (`--no-input`), and `SetInput`; on non-TTY or `--no-input`, report a `KindUsage` error.
- **Color**: disable ANSI when `--no-color` is set or `TERM=dumb` (`rich.NoColor`).
