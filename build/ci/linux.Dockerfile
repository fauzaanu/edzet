# Ubuntu 24.04 image for the Linux and Windows jobs of the local CI gate,
# matching the ubuntu-24.04 GitHub runners: the GTK packages from
# build/ci/linux-packages.txt and the Go version from go.mod.
FROM ubuntu:24.04
ARG GO_VERSION
ARG TARGETARCH
COPY linux-packages.txt /tmp/linux-packages.txt
RUN apt-get update \
 && xargs -a /tmp/linux-packages.txt apt-get install -y --no-install-recommends \
    ca-certificates curl git make file zip unzip \
 && rm -rf /var/lib/apt/lists/*
RUN curl -fsSL "https://go.dev/dl/go${GO_VERSION}.linux-${TARGETARCH}.tar.gz" | tar -C /usr/local -xz
ENV PATH=/usr/local/go/bin:/root/go/bin:$PATH GOTOOLCHAIN=local
