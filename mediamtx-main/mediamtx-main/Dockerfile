# syntax=docker/dockerfile:1

#################################################################
# Build stage: compile the mediamtx binary from source
FROM golang:1.26-alpine3.23 AS build

WORKDIR /src

# Cache dependencies first
COPY go.mod go.sum ./
RUN go mod download

# Build a static binary (CGO disabled -> runs on scratch/alpine)
COPY . .

# Generate the embedded assets that //go:embed requires but which are not
# checked into the source tree:
#   - internal/core/VERSION                 (falls back to v0.0.0 without a .git dir)
#   - internal/servers/hls/hls.min.js       (downloads the bundled hls.js player)
RUN go generate ./internal/core/... ./internal/servers/hls/...

RUN CGO_ENABLED=0 go build -ldflags "-s -w" -o /mediamtx .

#################################################################
# Runtime stage
FROM alpine:3.23

# ffmpeg is used by the "test" demo path (runOnDemand) and for publishing sources
RUN apk add --no-cache ca-certificates ffmpeg

COPY --from=build /mediamtx /mediamtx
COPY mediamtx.yml /mediamtx.yml

ENTRYPOINT [ "/mediamtx" ]
