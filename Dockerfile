FROM golang:alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -ldflags "-s -w" -o /out/media-scripts ./cmd/media-scripts

FROM alpine:3.21

RUN apk add --no-cache ca-certificates git tzdata

COPY --from=builder /out/media-scripts /usr/local/bin/media-scripts

ENV MEDIA_SCRIPTS_CONFIG_DIR=/config \
    MEDIA_SCRIPTS_ADDR=0.0.0.0:8787 \
    MEDIA_SCRIPTS_NO_BROWSER=1

VOLUME /config
EXPOSE 8787

ENTRYPOINT ["/usr/local/bin/media-scripts"]
