# syntax=docker/dockerfile:1

FROM golang:1.23-alpine AS build
WORKDIR /src
COPY . .
# No go.sum is checked in; resolve and lock dependencies at build time.
RUN go mod tidy
RUN CGO_ENABLED=0 go build -ldflags "-s -w" -o /rts-api ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /rts-api /rts-api
EXPOSE 8080
ENTRYPOINT [ "/rts-api" ]
