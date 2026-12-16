# syntax=docker/dockerfile:1.7
# Production image for ez-gen-api (Story Flow API).
# ASR is served by the hosted Gemini audio model (EDITOR_ASR_PROVIDER=gemini), so the
# image carries no Python / onnxruntime / ASR model. ffmpeg stays — it drives video
# editing/export and extracts the audio that is sent to Gemini.
# Base is Debian slim; with the local ASR removed an Alpine base is now also viable
# (watch the DejaVu font path if you switch).

############################
# 1) Build Go binaries
############################
FROM golang:1.26-bookworm AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/ez-gen-api . && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/migrate ./migrate

############################
# 2) Runtime
############################
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates tzdata ffmpeg fonts-dejavu-core curl && \
    rm -rf /var/lib/apt/lists/* && \
    # Code defaults to the Alpine font path; keep it valid on Debian.
    mkdir -p /usr/share/fonts/dejavu && \
    ln -s /usr/share/fonts/truetype/dejavu/DejaVuSans.ttf /usr/share/fonts/dejavu/DejaVuSans.ttf && \
    useradd --system --uid 10001 --create-home --home-dir /home/app app

WORKDIR /app
COPY --from=builder /out/ez-gen-api /out/migrate /app/
COPY migrations     /app/migrations

# ffmpeg scratch space lives on a volume in prod (see infra/docker-compose.prod.yml)
RUN mkdir -p /tmp/ez-gen && chown -R app:app /tmp/ez-gen /app
ENV TZ=Asia/Bangkok \
    ENV=production \
    PORT=8080 \
    TMPDIR=/tmp/ez-gen \
    EDITOR_ASR_PROVIDER=gemini

USER app
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=3s --start-period=20s --retries=4 \
  CMD curl -fsS http://127.0.0.1:8080/health || exit 1
CMD ["/app/ez-gen-api"]
