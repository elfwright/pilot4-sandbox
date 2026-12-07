# The image every Forge run of this repository runs in, and its merge gate.
#
# Python 3.12 on Debian bookworm (glibc 2.36, with bash, coreutils, git, curl, make and
# ca-certificates), plus the toolchains CI sets up: Go 1.23 (backend/, database/, make generate),
# Node 22 and npm (frontend/, the openapi-generator wrapper), a Java 17 runtime (make generate),
# the openapi-generator jar openapitools.json pins, and the temporal CLI that
# orchestrator/tests/test_workflow.py starts its local dev server with.
#
# Every tool is copied from an image: the build reaches no apt mirror.
FROM python:3.12-bookworm@sha256:d1f53c761efb83cc3c238a8ee02e85384c7482f2b282fcbc817e5a38e3d55cd7

LABEL com.forge.harness=mounted

COPY --from=golang:1.23-bookworm@sha256:167053a2bb901972bf2c1611f8f52c44d5fe7e762e5cab213708d82c421614db /usr/local/go /usr/local/go
COPY --from=node:22-bookworm@sha256:452a97b71465cc1dfb61eddf8e5f3b6f156bab7de21f37d25d8a61eaccc24844 /usr/local/bin/node /usr/local/bin/node
COPY --from=node:22-bookworm@sha256:452a97b71465cc1dfb61eddf8e5f3b6f156bab7de21f37d25d8a61eaccc24844 /usr/local/lib/node_modules/npm /usr/local/lib/node_modules/npm
COPY --from=eclipse-temurin:17-jre@sha256:d5ba8a33c5ed157816c148ec3010926438430d197cd435324c9ef17fd86df75f /opt/java/openjdk /opt/java/openjdk
# The generator jar openapitools.json pins (7.28.0). The wrapper `make generate` runs looks for it
# at .tools/openapi-generator/7.28.0.jar, where the gate's codegen-jar step copies it, so no run
# downloads it from Maven Central. Bump both when openapitools.json moves.
COPY --from=openapitools/openapi-generator-cli:v7.28.0@sha256:249e571fca62e542534772bbc20a9f9f76bccedd3632c865a9c12a0450cbfb30 /opt/openapi-generator/modules/openapi-generator-cli/target/openapi-generator-cli.jar /opt/openapi-generator/7.28.0.jar
# The CLI of the dev server docker-compose.yaml runs (Temporal 1.25.1, CLI 1.1.0), a static binary.
COPY --from=temporalio/admin-tools:1.25.1-tctl-1.18.1-cli-1.1.0@sha256:e0c2b2c9cab1f06c5a3738cae556537d371f8020cb879c7600735e9d3ef7f82d /usr/local/bin/temporal /usr/local/bin/temporal

ENV JAVA_HOME=/opt/java/openjdk \
    PATH=/usr/local/go/bin:/opt/java/openjdk/bin:$PATH

RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
 && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx \
 && useradd --create-home --uid 1001 --user-group --shell /bin/bash runner \
 && mkdir -p /work /pnpm-store \
 && chown runner:runner /work /pnpm-store

WORKDIR /work
USER runner
