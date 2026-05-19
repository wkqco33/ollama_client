# Build stage
FROM golang:alpine AS builder

# Install build dependencies (bash is required by Makefile)
RUN apk add --no-cache git make bash

WORKDIR /app

# Cache dependencies
COPY go.mod go.sum ./
RUN go mod download

# Copy the rest of the source code
COPY . .

# Build the application statically (using Makefile to inject version info)
RUN CGO_ENABLED=0 GOOS=linux make build

# Final stage
FROM alpine:latest

# Install runtime dependencies (certificates for HTTPS, tzdata for timezones)
RUN apk --no-cache add ca-certificates tzdata

WORKDIR /app

# Copy the built executable
COPY --from=builder /app/build/ollama-client /usr/local/bin/ollama-client

# Create a non-root user for security
RUN adduser -D -g '' ollama_user && chown -R ollama_user:ollama_user /app
USER ollama_user

# Set entrypoint
ENTRYPOINT ["ollama-client"]
