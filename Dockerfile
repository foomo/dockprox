FROM debian:stable-slim@sha256:a64d9dbf633e2a2503afac76be521dc25d9b5765150b30d31a3914d4ae969cab

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates openconnect ocproxy \
    && rm -rf /var/lib/apt/lists/*

RUN useradd -m -u 1001 dockprox

COPY dockprox /usr/bin/

USER dockprox
WORKDIR /home/dockprox

ENTRYPOINT ["dockprox"]
