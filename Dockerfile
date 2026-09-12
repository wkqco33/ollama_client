# 빌드 스테이지
FROM golang:alpine AS builder

WORKDIR /app

# 의존성 레이어 캐시
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Taskfile.yml과 동일한 ldflags로 버전 정보를 주입한다.
ARG VERSION=dev
ARG COMMIT=dev
ARG DATE=unknown
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w \
      -X 'ollama_client/internal/buildinfo.Version=${VERSION}' \
      -X 'ollama_client/internal/buildinfo.Commit=${COMMIT}' \
      -X 'ollama_client/internal/buildinfo.Date=${DATE}'" \
    -o /app/build/ollac .

# 실행 스테이지 (재현 가능한 빌드를 위해 마이너 버전 고정)
FROM alpine:3.20

# ca-certificates: HTTPS(TLS) 통신, tzdata: 시간대
# bash/ripgrep: 에이전트 도구(shell_run, grep_search) 실행에 필요
# less: 긴 출력 페이저(PAGER 기본값 less -FIRX)에 필요
RUN apk --no-cache add ca-certificates tzdata bash ripgrep less

WORKDIR /app

COPY --from=builder /app/build/ollac /usr/local/bin/ollac

# 비루트 사용자로 실행
RUN adduser -D -g '' ollama_user && chown -R ollama_user:ollama_user /app
USER ollama_user

ENTRYPOINT ["ollac"]
