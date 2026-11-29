FROM golang:1.25-bookworm

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /usr/local/bin/husky-api ./cmd/api \
    && CGO_ENABLED=0 go build -o /usr/local/bin/husky-worker ./cmd/worker
