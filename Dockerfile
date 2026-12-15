# syntax=docker/dockerfile:1.7
# Production image for ez-gen-api (Story Flow API).
# Runtime is Debian (not Alpine) because the Typhoon ASR runner needs
# onnxruntime, which ships glibc wheels only.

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
# 2) Download pinned Typhoon ASR model (same revision as scripts/typhoon/setup-local.sh)
############################
FROM debian:bookworm-slim AS asr-model
RUN apt-get update && apt-get install -y --no-install-recommends curl ca-certificates && rm -rf /var/lib/apt/lists/*
ARG TYPHOON_REVISION=04af3e7b6d822cb2807bc539301669d4f84691e7
ARG HF=https://huggingface.co/wannaphong/typhoon-asr-realtime-onnx/resolve/${TYPHOON_REVISION}
WORKDIR /models/typhoon-asr
RUN curl -fL --retry 3 -o encoder-fastconformer-quran-ar.onnx       "${HF}/encoder-fastconformer-quran-ar.onnx" && \
    curl -fL --retry 3 -o decoder_joint-fastconformer-quran-ar.onnx "${HF}/decoder_joint-fastconformer-quran-ar.onnx" && \
    curl -fL --retry 3 -o vocab.json                                "${HF}/tokenizer/vocab.json"

############################
# 3) Python runtime for Typhoon runner
############################
FROM debian:bookworm-slim AS asr-venv
RUN apt-get update && apt-get install -y --no-install-recommends python3 python3-venv && rm -rf /var/lib/apt/lists/*
COPY scripts/typhoon/requirements.txt scripts/typhoon/constraints.txt /tmp/typhoon/
RUN python3 -m venv /opt/typhoon-venv && \
    /opt/typhoon-venv/bin/pip install --no-cache-dir --upgrade pip && \
    /opt/typhoon-venv/bin/pip install --no-cache-dir -r /tmp/typhoon/requirements.txt

############################
# 4) Runtime
############################
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates tzdata ffmpeg fonts-dejavu-core python3 libsndfile1 curl && \
    rm -rf /var/lib/apt/lists/* && \
    # Code defaults to the Alpine font path; keep it valid on Debian.
    mkdir -p /usr/share/fonts/dejavu && \
    ln -s /usr/share/fonts/truetype/dejavu/DejaVuSans.ttf /usr/share/fonts/dejavu/DejaVuSans.ttf && \
    useradd --system --uid 10001 --create-home --home-dir /home/app app

WORKDIR /app
COPY --from=asr-venv  /opt/typhoon-venv /opt/typhoon-venv
COPY --from=asr-model /models /app/models
COPY --from=builder   /out/ez-gen-api /out/migrate /app/
COPY migrations        /app/migrations
COPY scripts/typhoon/transcribe.py /app/scripts/typhoon/transcribe.py

# ffmpeg/ASR scratch space lives on a volume in prod (see infra/docker-compose.prod.yml)
RUN mkdir -p /tmp/ez-gen && chown -R app:app /tmp/ez-gen /app
ENV TZ=Asia/Bangkok \
    ENV=production \
    PORT=8080 \
    TMPDIR=/tmp/ez-gen \
    EDITOR_ASR_PROVIDER=typhoon \
    TYPHOON_PYTHON=/opt/typhoon-venv/bin/python \
    TYPHOON_RUNNER=/app/scripts/typhoon/transcribe.py \
    TYPHOON_MODEL_PATH=/app/models/typhoon-asr \
    TYPHOON_MODEL_VERSION=hf04af3e7b6d822cb2807bc539301669d4f84691e7-pythaiasr2.3.0-ort1.23.2

USER app
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=3s --start-period=20s --retries=4 \
  CMD curl -fsS http://127.0.0.1:8080/health || exit 1
CMD ["/app/ez-gen-api"]
