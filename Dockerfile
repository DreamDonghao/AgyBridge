FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS frontend
WORKDIR /web
COPY web/package*.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY web/embed.go ./web/
COPY internal/ ./internal/
COPY --from=frontend /web/dist ./web/dist
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /agybridge ./cmd/agybridge

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates curl libstdc++6 bubblewrap git \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --create-home --shell /bin/bash agy
RUN curl --retry 3 -fsSL https://antigravity.google/cli/install.sh -o /tmp/install.sh \
    && bash /tmp/install.sh \
    && install -m 0755 /root/.local/bin/agy /usr/local/bin/agy \
    && rm -f /tmp/install.sh /root/.local/bin/agy
COPY --from=build /agybridge /usr/local/bin/agybridge
ENV HOME=/home/agy AGYBRIDGE_ADDR=0.0.0.0:7779
USER agy
WORKDIR /home/agy
RUN agy login --help
EXPOSE 7779
ENTRYPOINT ["/usr/local/bin/agybridge"]
