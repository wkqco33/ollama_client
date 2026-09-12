#!/usr/bin/env bash
#
# 커버리지 게이트.
#   - total: 전체 커버리지 임계값 검사
#   - pkg:   패키지별 커버리지 임계값 검사
#   - all:   둘 다 (기본값)
#
# Taskfile.yml의 test-cover-gate(-pkg)와 .github/workflows/test.yml이 공통으로 사용한다.
# 임계값을 바꿀 때는 이 파일만 수정하면 된다(중복 관리 금지).
#
# 임계값은 CI(Linux)와 로컬(macOS) 실측값 중 낮은 값보다 3~5%p 여유를 두고 정한다.
# 커버리지는 플랫폼·테스트 환경에 따라 수 %p 달라질 수 있다.
#
# 사용법: scripts/check-coverage.sh [total|pkg|all] [coverage-profile]
set -euo pipefail

TOTAL_THRESHOLD=45

# "패키지:임계값" 목록 (실측: cmd 36.7, ollama 78.3, orchestrator 49.9, rag 91.5,
# prompt 86.9, session 72.8, config 70.8, tools 63.7, memory 54.2, summarizer 74.4,
# logging 88.9, app 100.0, apperrors 100.0, modelprofile 92.3, mcp 25.8, ui 39.3)
PKGS="
./cmd:33
./internal/ollama:73
./internal/orchestrator:45
./internal/rag:86
./internal/prompt:80
./internal/session:68
./internal/config:65
./internal/tools:55
./internal/memory:50
./internal/summarizer:70
./internal/logging:83
./internal/app:95
./internal/apperrors:90
./internal/modelprofile:85
./internal/mcp:22
./internal/ui:35
"

MODE=${1:-all}

check_total() {
  local profile=${1:-coverage.out}

  # 전체 커버리지: 프로파일이 없으면 생성한다.
  if [ ! -f "$profile" ]; then
    echo "커버리지 프로파일이 없어 생성합니다: $profile"
    go test ./... -coverprofile="$profile" >/dev/null
  fi

  local coverage
  coverage=$(go tool cover -func="$profile" | tail -1 | awk '{print $3}' | tr -d '%')
  echo "Total coverage: ${coverage}% (threshold ${TOTAL_THRESHOLD}%)"
  if awk -v c="${coverage}" -v t="${TOTAL_THRESHOLD}" 'BEGIN { exit !(c < t) }'; then
    echo "❌ 전체 커버리지 ${coverage}%가 임계값 ${TOTAL_THRESHOLD}% 미만입니다."
    return 1
  fi
  return 0
}

# 패키지별 커버리지: GNU grep -P에 의존하지 않도록 sed로 파싱한다.
check_pkgs() {
  local fail=0
  local entry pkg threshold cov
  for entry in $PKGS; do
    pkg="${entry%%:*}"
    threshold="${entry##*:}"
    cov=$(go test -cover "${pkg}" 2>/dev/null | sed -n 's/.*coverage: \([0-9.][0-9.]*\)% of statements.*/\1/p' | head -1)
    if [ -z "$cov" ]; then
      echo "❌ ${pkg}: 커버리지를 측정하지 못했습니다 (실패 처리)"
      fail=1
      continue
    fi
    echo "${pkg}: ${cov}% (threshold ${threshold}%)"
    if awk -v c="${cov}" -v t="${threshold}" 'BEGIN { exit !(c < t) }'; then
      echo "❌ ${pkg} 커버리지 ${cov}%가 임계값 ${threshold}% 미만입니다."
      fail=1
    fi
  done
  return "$fail"
}

case "$MODE" in
  total) check_total "${2:-coverage.out}" ;;
  pkg) check_pkgs ;;
  all)
    check_total "${2:-coverage.out}"
    check_pkgs
    ;;
  *)
    echo "사용법: $0 [total|pkg|all] [coverage-profile]" >&2
    exit 2
    ;;
esac
