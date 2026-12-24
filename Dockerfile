# Copyright (C) 2026 Прокофьев Даниил <d@dvprokofiev.ru>
# Лицензировано под GNU Affero General Public License v3.0
# Часть проекта генератора рассадок
FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o seating-server .

FROM alpine:3.21

RUN apk --no-cache add ca-certificates && \
    addgroup -S app && \
    adduser -S -G app app

WORKDIR /app

COPY --from=builder /app/seating-server .

USER app

EXPOSE 5000

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:${PORT:-5000}/health || exit 1

CMD ["./seating-server"]
