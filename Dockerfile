# Multi-stage Dockerfile for Dingles
# Stage 1: Build and test
FROM golang:1.24-alpine AS builder

ARG VERSION=dev

RUN apk add --no-cache git

WORKDIR /app
COPY go.mod ./
RUN go mod download

COPY . .
RUN go build -ldflags "-X main.version=${VERSION}" -o dingles ./cmd/dingles
RUN git init && git config user.email "docker@test.com" && git config user.name "Docker" && git commit --allow-empty -m "init"
RUN go test ./...

# Stage 2: Final minimal image
FROM alpine:latest

RUN apk add --no-cache git ca-certificates

WORKDIR /workspace
COPY --from=builder /app/dingles /usr/local/bin/dingles

ENTRYPOINT ["dingles"]
CMD ["--help"]
