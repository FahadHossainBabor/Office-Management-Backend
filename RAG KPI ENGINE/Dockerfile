FROM golang:1.22-alpine AS build
WORKDIR /app
COPY go.mod go.sum* ./
RUN go mod download || true
COPY . .
RUN go build -o rag-engine ./cmd/server

FROM alpine:3.20
WORKDIR /app
COPY --from=build /app/rag-engine ./rag-engine
EXPOSE 8085
CMD ["./rag-engine"]
