# syntax=docker/dockerfile:1

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/build ./web/build
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /weread ./cmd/weread

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 1000 weread
COPY --from=server /weread /usr/local/bin/weread
USER weread
ENV WEREAD_ADDR=:8080 WEREAD_DATA=/data WEREAD_LIBRARY=/books
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["weread"]
