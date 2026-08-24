# 기여 가이드

`ollac` 오픈소스 프로젝트에 관심을 가져주셔서 감사합니다.  
이 문서는 프로젝트에 기여하는 분들이 지켜야 할 절차와 개발 규칙을 정리한 것입니다.

## 프로젝트 개요

- **언어**: Go (go 1.26.3), 표준 라이브러리 중심, 외부 의존성 최소화
- **CLI 프레임워크**: `github.com/wkqco33/wcli`
- **문서/코멘트**: 한국어로 작성
- **저장소**: https://github.com/wkqco33/ollama_client

## 시작하기

```bash
git clone https://github.com/wkqco33/ollama_client.git
cd ollama_client
task build        # ./build/ollac 빌드
task run          # go run .
```

사전 요구사항:
- Go 1.26 이상
- [task](https://taskfile.dev) (Taskfile.yml 기반 명령어 실행)

## 기여 절차

1. **이슈 확인**: 작업 전 GitHub 이슈에서 중복 여부를 확인하고, 없으면 새 이슈를 열어 계획을 공유한다.
2. **브랜치 생성**: 기능/수정 단위로 브랜치를 분리한다.
   ```bash
   git checkout -b feat/<기능명>
   git checkout -b fix/<버그명>
   ```
3. **개발 & 테스트**: 아래 "개발 규칙"과 "완료 체크리스트"를 따른다.
4. **커밋**: 커밋 컨벤션을 준수하여 작은 단위로 커밋한다.
5. **PR 생성**: 변경 사항, 테스트 결과, 관련 이슈 번호를 PR 설명에 작성한다.
6. **리뷰 반영**: 리뷰어의 피드백을 반영하고 대화형으로 충돌을 해결한다.

## 개발 규칙

- **함수형 + 데이터 중심**: 불필요한 객체지향 추상화나 계층은 지양하고, 간단한 함수와 데이터 스키마로 표현한다.
- **성능 최우선**: 성능을 희생하면서까지 복잡한 설계는 하지 않는다.
- **에러 통일**: 모든 에러는 `apperrors.New(kind, op, msg, err)`로 감싼다. 사용자 메시지는 `apperrors.UserMessage`, 종료 코드는 `apperrors.ExitCode`를 사용한다.
- **로깅**: 표준 `log/slog`를 사용하고, `runtime.Logger.Debug/Warn/Error`를 이용한다. API 키 등 시크릿은 절대 로그에 남기지 않는다.
- **인터페이스 주입**: 프로덕션 구현을 직접 받는 대신 인터페이스(`cmd.ModelClient`, `orchestrator.ModelClient`, `ui.Interactor`, `tools.Tool` 등)에 의존해 테스트 가능하게 작성한다.
- **환경변수/홈 경로 직접 접근 금지**: 생성자에서 주입하거나 필드로 받는다.

## 커밋 컨벤션

형식: `type(scope): 설명`

- type: `feat`, `fix`, `refactor`, `test`, `docs`, `chore`, `perf`, `security`
- 예: `feat(orchestrator): X 추가`, `test(cmd): 헬퍼 테스트 확충`
- 본문은 필요한 경우 한국어로 간결히 작성한다.

## 테스트 작성 규칙

- 테스트는 **검증용**으로 작성하며, 빠르고 독립적이어야 한다.
- `io.Writer` 주입으로 출력을 버퍼로 검증하고, `time.Sleep`은 주입 가능해야 한다.
- 전역 가변 상태를 금지하고, 테스트는 프로덕션 코드와 같은 패키지(`package xxx`)에 둔다.
- 주요 기능을 추가할 때는 테스트 코드도 함께 작성한다.

## 완료 체크리스트

PR 제출 전 반드시 다음을 모두 통과해야 한다.

```bash
go build ./...
go vet ./...
go test -race ./...
task test-cover-gate-pkg   # 패키지별 커버리지 게이트 통과 확인
```

커버리지 게이트 임계값(패키지별 최소 %)은 `.github/workflows/test.yml`과 `Taskfile.yml`에 정의되어 있다.  
임계값 변경 시 두 파일을 함께 수정한다.

## 이슈/PR 템플릿

- 버그 리포트: 재현 단계, 기대 동작, 실제 동작, 환경(OS/Go 버전/모델)을 포함한다.
- 기능 제안: 배경, 목표, 동작 예시(명령어)를 포함한다.

## 라이선스

이 프로젝트는 **MIT 라이선스**로 배포됩니다. 기여 시 기여한 코드는 동일한 라이선스 조건에 따라 배포됨에 동의하는 것으로 간주합니다.
