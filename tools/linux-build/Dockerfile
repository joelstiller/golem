# Builds the Linux release tarball. Run from the repo root via tools/build-linux.ps1,
# or directly:
#
#   docker build -f tools/linux-build/Dockerfile --output build/linux .
#
# The build runs on Ubuntu 22.04 on purpose: a binary linked against its glibc
# (2.35) also runs on everything newer — Mint 21/22, Ubuntu 22.04+, Debian 12+,
# Arch, Fedora. It links WebKitGTK 4.1 (the webkit2_41 tag) because 4.0 has been
# dropped from Arch and from Ubuntu 24.04 / Mint 22.

FROM ubuntu:22.04 AS build

ARG GO_VERSION=1.26.2
ARG NODE_VERSION=24.15.0
ARG WAILS_VERSION=v2.12.0

ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
        ca-certificates curl xz-utils build-essential pkg-config \
        libgtk-3-dev libwebkit2gtk-4.1-dev \
    && rm -rf /var/lib/apt/lists/*

RUN curl -fsSL https://go.dev/dl/go${GO_VERSION}.linux-amd64.tar.gz | tar -C /usr/local -xz \
 && curl -fsSL https://nodejs.org/dist/v${NODE_VERSION}/node-v${NODE_VERSION}-linux-x64.tar.xz \
        | tar -C /usr/local -xJ --strip-components=1
ENV PATH=/usr/local/go/bin:/root/go/bin:$PATH
RUN go install github.com/wailsapp/wails/v2/cmd/wails@${WAILS_VERSION}

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

# The root package embeds frontend/dist, which only exists after wails build,
# so the tests cover internal/ only.
RUN go test ./internal/... \
 && wails build -clean -tags webkit2_41

# Assemble golem-<version>-linux-amd64.tar.gz
RUN set -e; \
    version=$(sed -n 's/.*"productVersion": *"\([^"]*\)".*/\1/p' wails.json); \
    name=golem-v${version}-linux-amd64; \
    mkdir -p /out/$name; \
    cp build/bin/golem /out/$name/golem; \
    cp tools/linux-build/README.txt LICENSE SCRIPTING.md /out/$name/; \
    tar -C /out -czf /out/$name.tar.gz $name; \
    rm -rf /out/$name

FROM scratch
COPY --from=build /out/ /
