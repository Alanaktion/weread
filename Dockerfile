# syntax=docker/dockerfile:1

# Build stages run on the build machine's own platform and cross-compile, so
# multi-arch images don't run npm or the Go compiler under emulation.
FROM --platform=$BUILDPLATFORM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS server
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/build ./web/build
# nodynamic: keep gen2brain/webp from linking purego, which makes the binary
# dynamically linked against a libc loader that cross-builds get wrong.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -tags nodynamic -trimpath -ldflags="-s -w" -o /weread ./cmd/weread

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 1000 weread
COPY --from=server /weread /usr/local/bin/weread
USER weread
ENV WEREAD_ADDR=:8080 WEREAD_DATA=/data WEREAD_LIBRARY=/books
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["weread"]
