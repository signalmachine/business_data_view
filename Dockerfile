# Stage 1: Build SvelteKit SPA dist
FROM node:20-alpine AS frontend-builder
WORKDIR /app/web/server
COPY web/server/package*.json ./
RUN npm ci
COPY web/server ./
RUN npm run build

# Stage 2: Build Go binary with embedded frontend dist
FROM golang:1.23-alpine AS backend-builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend-builder /app/web/server/dist ./web/server/dist
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-w -s" -o /finance_server ./cmd/server/main.go

# Stage 3: Minimal runtime container
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -S appgroup && adduser -S appuser -G appgroup
WORKDIR /app
COPY --from=backend-builder /finance_server .

USER appuser
ENV PORT=8080
EXPOSE 8080
CMD ["./finance_server"]

