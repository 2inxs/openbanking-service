# syntax=docker/dockerfile:1
FROM golang:1.27.2-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -o /out/api ./cmd/api && \
    CGO_ENABLED=0 go build -trimpath -o /out/mockbank ./cmd/mockbank

FROM golang:1.27.2-alpine AS migrate-build
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go install -tags pgx5 github.com/golang-migrate/migrate/v4/cmd/migrate@v4.20.1

FROM alpine:3.23 AS runtime
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S -g 10001 app && adduser -S -D -H -u 10001 -G app app
WORKDIR /app
USER app

FROM runtime AS api
COPY --from=build /out/api /app/api
EXPOSE 8080
ENTRYPOINT ["/app/api"]

FROM runtime AS mockbank
COPY --from=build /out/mockbank /app/mockbank
EXPOSE 8081
ENTRYPOINT ["/app/mockbank"]

FROM runtime AS migrate
COPY --from=migrate-build /go/bin/migrate /app/migrate
COPY migrations /migrations
ENTRYPOINT ["/app/migrate", "-path", "/migrations"]
