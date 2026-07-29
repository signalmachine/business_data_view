# Stage 1: Build static Go binary
FROM golang:1.23-alpine AS builder
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /finance_server ./cmd/server/main.go

# Stage 2: Minimal runtime image
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app
COPY --from=builder /finance_server .
COPY migrations ./migrations
COPY web/public ./web/public

EXPOSE 8080
CMD ["./finance_server"]
