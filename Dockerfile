FROM golang:1.25-alpine AS builder

ARG BUILD_VERSION=dev

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X main.buildVersion=${BUILD_VERSION}" -o /out/JavInfoApi ./cmd/javinfoapi

FROM alpine:3.20

ARG BUILD_VERSION=dev

LABEL org.opencontainers.image.title="JavInfoApi"
LABEL org.opencontainers.image.description="Metadata aggregation API for JavHub"
LABEL org.opencontainers.image.version=${BUILD_VERSION}

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

COPY --from=builder /out/JavInfoApi /usr/local/bin/JavInfoApi
COPY docs/sql ./docs/sql

EXPOSE 18080

HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD wget -qO- http://127.0.0.1:18080/health >/dev/null || exit 1

ENTRYPOINT ["JavInfoApi"]
