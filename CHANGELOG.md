# Changelog

이 프로젝트의 모든 주요 변경 사항을 이 문서에 기록합니다.

형식은 [Keep a Changelog](https://keepachangelog.com/ko/1.1.0/)를 따르고,
버전은 [유의적 버전](https://semver.org/lang/ko/)을 따릅니다.
0.y.z 버전은 공개 API가 아직 안정적이지 않음을 의미합니다.

## [Unreleased]

## [0.3.0] - 2026-09-12

### Added

- 전역 플래그 `-q/--quiet`, `--no-color`, `--no-input`, `-y/--yes`, `-d/--debug` 단축키 추가
- `--version` 플래그 추가 (기존 `version` 서브커맨드 유지)
- `version`, `model list`, `mcp list`, `preset list`에 `--json` 기계 판독 출력 추가
- 하위 커맨드 도움말에 전체 실행 경로·예시·문서/이슈 링크 표시
- 알 수 없는 명령에 대해 유사 명령 제안과 함께 사용법 오류(종료 코드 2) 반환
- 설정 파일 경로를 `OLLAC_CONFIG` 환경변수로 재정의 가능
- 설정 파일의 `~` 경로(`rag_index_path`, `session_dir`, `prompt_template_dir`) 자동 확장
- RAG 인덱싱에 배치 임베딩(`/api/embed`) 적용 — 파일당 1회 요청, 미지원 시 순차 호출 폴백
- `internal/ui` 비대화형 프롬프트 처리 테스트, `internal/apperrors`/`internal/modelprofile` 테스트 대폭 확충
- `.golangci.yml` 정적 분석 설정과 `task lint` 추가

### Changed

- `--format json`(모델 응답 형식)과 구분되는 CLI 출력용 `--json` 도입에 맞춰 목록 명령 출력 분리
- `config show`가 설정 경로를 stderr로, JSON 본문만 stdout으로 출력 (파이프 안전)
- thinking 출력을 stdout에서 stderr로 이동 (결과는 stdout, 진행·상태는 stderr)
- 긴 출력 페이저는 터미널일 때만 실행하고 기본값을 `less -FIRX`로 변경 (`PAGER=`는 비활성화)
- RAG 인덱스 저장을 들여쓰기 없는 JSON으로 변경 (파일 크기 약 1.8배 절감)
- 커버리지 게이트를 GNU `grep -P` 의존 없이 동작하도록 수정, 측정 실패 시 실패 처리
- 커버리지 게이트의 패키지 목록·임계값을 `scripts/check-coverage.sh` 한 곳으로 통합
  (Taskfile·CI 중복 제거), 플랫폼 차이를 반영해 CI·로컬 실측 최솟값 기준으로 재보정
- `clean`의 `--yes`를 전역 플래그로 통합 (동작은 동일)

### Fixed

- 서브커맨드 앞에 전역 플래그를 두면 명령이 실행되지 않고 도움말만 출력되던 문제
- 알 수 없는 명령이 종료 코드 0으로 성공 처리되던 문제
- `/dev/null`·리다이렉트 출력을 터미널로 오인해 색상·스피너가 켜지던 문제
- 파괴적 작업 확인이 비대화형 환경에서 불명확한 오류(종료 코드 4)로 실패하던 문제
- 모델 호출 재시도가 마지막 시도 후에도 불필요하게 대기하던 문제
- `Dockerfile`이 제거된 Makefile을 참조해 빌드가 실패하던 문제

### Security

- Gemini API 키를 URL 쿼리 대신 `x-goog-api-key` 헤더로 전달 (프록시·서버 로그 노출 방지)
- `allowed_http_domains` 검사를 부분 문자열 매칭에서 호스트 정확 비교로 교체
  (`evil.com/?x=allowed.com` 같은 우회 차단, 선행 `.`으로 하위 도메인 허용)

## [0.2.0] - 2026-08-24

### Added

- MIT 라이선스, CONTRIBUTING, SECURITY, CODE_OF_CONDUCT 문서 (오픈소스 공개 준비)
- `clean` 커맨드와 캐시 삭제 옵션
- GitHub Actions 릴리스 워크플로우 (6개 플랫폼 크로스 빌드, SHA-256 체크섬)
- gitleaks 기반 전체 히스토리 시크릿 스캔 CI

### Changed

- CLI 프레임워크를 cobra에서 `github.com/wkqco33/wcli`로 전환
- `ModelClient`, `Interactor` 인터페이스 도입으로 커맨드 계층 테스트 가능하게 개선
- 패키지별 커버리지 게이트 도입
- README와 주석 최신화

## [0.1.11] - 2026-07-16

### Changed

- 릴리스 노트와 빌드 설정 정리, 메모리 관리 개선

## [0.1.10] - 2026-07-15

### Added

- MCP 클라이언트 컨텍스트 지원, 설정 확장

## [0.1.9] - 2026-07-01

### Added

- 커밋 메시지 생성 언어 선택(`--lang`) 기능

## [0.1.8] - 2026-06-29

### Added

- `analyze` 커맨드 추가

### Changed

- 빌드 시스템을 Make에서 Task로 전환

## [0.1.7] - 2026-06-28

### Changed

- CLI 커맨드 구조 정리 및 의존성 갱신

## [0.1.6] - 2026-05-22

### Changed

- 바이너리·패키지 이름을 `ollac`으로 변경

## [0.1.5] - 2026-05-21

### Added

- Gemini 연동(하이브리드 라우팅) 지원

### Changed

- 커맨드 런타임과 출력 포맷 헬퍼 정리

## [0.1.4] - 2026-05-20

### Changed

- 메모리 및 모델 프로파일 처리 개선

## [0.1.3] - 2026-05-20

### Added

- 이미지·PDF 미디어 처리와 `pipe` 연동

## [0.1.2] - 2026-05-20

### Changed

- 에이전트 프로파일 처리와 도구 결과 요약(summarizer) 개선

## [0.1.1] - 2026-05-20

### Changed

- `clean` 커맨드 동작 개선

## [0.1.0] - 2026-05-20

### Added

- 최초 릴리스: 채팅, 파이프 필터, 에이전트 실행, RAG, 세션, 설정 관리

[Unreleased]: https://github.com/wkqco33/ollama_client/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/wkqco33/ollama_client/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/wkqco33/ollama_client/compare/v0.1.11...v0.2.0
[0.1.11]: https://github.com/wkqco33/ollama_client/compare/v0.1.10...v0.1.11
[0.1.10]: https://github.com/wkqco33/ollama_client/compare/v0.1.9...v0.1.10
[0.1.9]: https://github.com/wkqco33/ollama_client/compare/v0.1.8...v0.1.9
[0.1.8]: https://github.com/wkqco33/ollama_client/compare/v0.1.7...v0.1.8
[0.1.7]: https://github.com/wkqco33/ollama_client/compare/v0.1.6...v0.1.7
[0.1.6]: https://github.com/wkqco33/ollama_client/compare/v0.1.5...v0.1.6
[0.1.5]: https://github.com/wkqco33/ollama_client/compare/v0.1.4...v0.1.5
[0.1.4]: https://github.com/wkqco33/ollama_client/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/wkqco33/ollama_client/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/wkqco33/ollama_client/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/wkqco33/ollama_client/compare/v0.1.0...v0.1.1
