# Single-image build for one-service hosting (Render): the Go server also serves the built
# frontend, so the page, /api and /ws share one origin. Local full-stack runs still use
# docker-compose.yml (nginx + backend), which builds frontend/ and backend/ separately.

# 1. Frontend: static files in /web/dist
FROM node:24.21.0-alpine3.24 AS web
WORKDIR /web
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

# 2. Backend: a static binary
FROM golang:1.27.1-alpine3.24 AS api
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -o /server ./cmd/server

# 3. Runtime: just the binary and the frontend files
FROM alpine:3.24
WORKDIR /app
COPY --from=api /server ./server
COPY --from=web /web/dist ./public
ENV STATIC_DIR=/app/public
# Render sets PORT; the server defaults to 8080 when it is unset.
EXPOSE 8080
CMD ["./server"]
