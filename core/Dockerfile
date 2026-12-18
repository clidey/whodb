# Copyright 2025 Clidey, Inc.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# IMAGE_VARIANT=default links DuckDB's prebuilt library, which on amd64 needs a CPU
# with AVX2, BMI2 and FMA (x86-64-v3). IMAGE_VARIANT=compat builds DuckDB from
# source without that requirement, for older CPUs; it is published as the
# `-compat` tags.
ARG IMAGE_VARIANT=default

# Keep the Node version in sync with .nvmrc at the CE repo root (CI reads it).
FROM node:26.14.0-alpine3.24 AS build-stage
RUN npm i -g pnpm@11.15.1
WORKDIR /app
COPY ./frontend/package.json ./frontend/pnpm-lock.yaml ./
ARG USE_PREBUILT_FRONTEND=false
# Skip test framework browser downloads - not needed for production builds
ENV PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1
RUN if [ "${USE_PREBUILT_FRONTEND}" != "true" ]; then pnpm install; fi
COPY ./frontend/ ./

ARG VERSION=dev
ENV VITE_APP_VERSION=${VERSION}
ENV WHODB_BUILD_SOURCEMAP=false
RUN if [ "${USE_PREBUILT_FRONTEND}" = "true" ]; then \
        test -d build && test -f build/index.html && test -f build/.whodb-edition && grep -qx 'ce' build/.whodb-edition; \
    else \
        pnpm run build:ce; \
    fi && \
    test -f build/.whodb-edition && grep -qx 'ce' build/.whodb-edition && \
    rm -f build/.whodb-edition
ARG TARGETARCH
ARG PLATFORM=docker

FROM golang:1.27.5-alpine3.24 AS backend-stage
SHELL ["/bin/ash", "-eo", "pipefail", "-c"]
RUN apk add --no-cache \
	gcc \
	g++ \
	musl-dev \
	git \
	ca-certificates \
	curl \
	binutils \
	upx

# DuckDB shared library, musl build. Version comes from go.mod:
# duckdb-go/v2 v2.XYYYZ.0 → vX.YY.Z
# default: the official prebuilt library.
# compat: built from source with the same extension set as the official one, but
# with DUCKDB_OPTIMIZATION_PROFILE=NONE so it does not target x86-64-v3.
COPY ./core/go.mod /tmp/go.mod
ARG TARGETARCH
ARG IMAGE_VARIANT
RUN ENCODED=$(grep 'github.com/duckdb/duckdb-go/v2 ' /tmp/go.mod | awk '{print $2}' | sed 's/v2\.//;s/\.[0-9]*$//') && \
    MAJOR=$((ENCODED / 10000)) && MINOR=$(( (ENCODED % 10000) / 100 )) && PATCH=$((ENCODED % 100)) && \
    DUCKDB_VERSION="v${MAJOR}.${MINOR}.${PATCH}" && \
    echo "DuckDB version: $DUCKDB_VERSION (${IMAGE_VARIANT})" && \
    mkdir -p /usr/local/include && \
    if [ "$IMAGE_VARIANT" = "compat" ]; then \
        apk add --no-cache cmake samurai make python3 linux-headers bash && \
        git clone --depth 1 --branch "${DUCKDB_VERSION}" https://github.com/duckdb/duckdb.git /tmp/duckdb && \
        make -C /tmp/duckdb release \
            GEN=ninja \
            DUCKDB_VERSION="${DUCKDB_VERSION}" \
            DUCKDB_OPTIMIZATION_PROFILE=NONE \
            EXTENSION_CONFIGS=/tmp/duckdb/.github/config/bundled_extensions.cmake \
            DUCKDB_CAPABILITIES="httplib loadable_extensions" \
            DISABLE_SHELL=1 \
            DISABLE_CPP_UNITTESTS=1 && \
        cp /tmp/duckdb/build/release/src/libduckdb.so /usr/local/lib/ && \
        cp /tmp/duckdb/src/include/duckdb.h /usr/local/include/ && \
        rm -rf /tmp/duckdb; \
    elif [ "$IMAGE_VARIANT" = "default" ]; then \
        if [ "$TARGETARCH" = "amd64" ]; then DUCKDB_ARCH="linux-amd64"; \
        elif [ "$TARGETARCH" = "arm64" ]; then DUCKDB_ARCH="linux-arm64"; \
        else echo "Unsupported architecture: $TARGETARCH" && exit 1; fi && \
        curl --fail --location --retry 5 --retry-delay 5 --retry-all-errors -o /tmp/libduckdb-musl.tar.gz \
            "https://github.com/duckdb/duckdb/releases/download/${DUCKDB_VERSION}/duckdb-shared-libs-${DUCKDB_ARCH}-musl.tar.gz" && \
        tar -xzf /tmp/libduckdb-musl.tar.gz -C /usr/local/lib libduckdb.so && \
        tar -xzf /tmp/libduckdb-musl.tar.gz -C /usr/local/include duckdb.h && \
        rm /tmp/libduckdb-musl.tar.gz; \
    else echo "Unsupported IMAGE_VARIANT: $IMAGE_VARIANT" && exit 1; fi && \
    strip --strip-unneeded /usr/local/lib/libduckdb.so

WORKDIR /app

# Copy core module files
COPY ./core/go.mod ./core/go.sum ./
RUN go mod download
COPY ./core/ ./

# COPY merges into an existing directory, so clear any local build that came in with
# ./core/ first; otherwise files the fresh build no longer has would still be embedded.
RUN rm -rf ./cmd/whodb/build
COPY --from=build-stage /app/build/ ./cmd/whodb/build/

# Build CE backend from the new entry point
ARG VERSION
ARG TARGETARCH
ARG PLATFORM
RUN CGO_CFLAGS="-Os -ffunction-sections -fdata-sections -fno-asynchronous-unwind-tables -fno-unwind-tables -flto -fvisibility=hidden" \
	CGO_LDFLAGS="-Wl,--gc-sections -Wl,--as-needed -flto -L/usr/local/lib -lduckdb" \
	CGO_ENABLED=1 GOOS=linux GOARCH=${TARGETARCH} go build -tags "prod duckdb_use_lib" -trimpath \
	-ldflags="-s -w -X github.com/clidey/whodb/core/src/env.ApplicationVersion=${VERSION} -X github.com/clidey/whodb/core/src/env.ApplicationEnvironment=${PLATFORM}-${TARGETARCH}" \
	-o /core ./cmd/whodb

RUN chmod +x /core && \
    upx --best /core

# Start command of the default image: checks the CPU, then runs /core.
RUN gcc -static -Os -o /docker-start ./docker/start.c && \
    strip /docker-start

RUN mkdir -p /runtime-libs && \
    chmod +x /usr/local/lib/libduckdb.so && \
    cp /usr/local/lib/libduckdb.so /runtime-libs/

# Pre-download BAML native library for the target architecture (musl for Alpine)
# Extract BAML version from go.mod to stay in sync
ARG TARGETARCH
RUN BAML_VERSION=$(grep 'github.com/boundaryml/baml ' go.mod | awk '{print $2}' | sed 's/^v//') && \
    if [ "$TARGETARCH" = "amd64" ]; then \
        BAML_ARCH="x86_64"; \
    elif [ "$TARGETARCH" = "arm64" ]; then \
        BAML_ARCH="aarch64"; \
    else \
        echo "Unsupported architecture: $TARGETARCH" && exit 1; \
    fi && \
    mkdir -p /baml-lib && \
    curl --fail --location --retry 5 --retry-delay 5 --retry-all-errors -o /baml-lib/libbaml_cffi.so \
        https://github.com/boundaryml/baml/releases/download/${BAML_VERSION}/libbaml_cffi-${BAML_ARCH}-unknown-linux-musl.so && \
    chmod +x /baml-lib/libbaml_cffi.so && \
    strip --strip-debug /baml-lib/libbaml_cffi.so && \
    cp /baml-lib/libbaml_cffi.so /runtime-libs/ && \
    echo "Downloaded BAML musl library for ${BAML_ARCH}"

FROM alpine:3.25 AS runtime
RUN apk add --no-cache ca-certificates libgcc libstdc++
WORKDIR /app
COPY --from=backend-stage /core /core
COPY --from=backend-stage /runtime-libs/ /usr/local/lib/
# Copy runtime native libraries and set BAML path via env var.
# (BAML Go client's isMusl() is not implemented, so we must use BAML_LIBRARY_PATH)
ENV BAML_LIBRARY_PATH=/usr/local/lib/libbaml_cffi.so

# Persist the session store (encrypted credentials + generated key) across
# container restarts. Mount a named volume to keep sessions across upgrades, and
# set WHODB_ENCRYPTION_KEY to a 64-char hex string for key portability.
ENV WHODB_DATA_DIR=/data
VOLUME /data

# On a CPU without AVX2/BMI2/FMA the default image dies while loading DuckDB,
# before /core can log anything. /docker-start reports that instead.
FROM runtime AS variant-default
COPY --from=backend-stage /docker-start /docker-start
CMD ["/docker-start"]

FROM runtime AS variant-compat
CMD ["/core"]

FROM variant-${IMAGE_VARIANT}
