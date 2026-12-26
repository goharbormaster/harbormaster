# HarborMaster image: serves the Web UI/API and manages clusters (including
# the cluster it runs in, via in-cluster config). The runtime includes
# kubectl + helm (app installs shell out to them), pluto + trivy (Update
# and Vulnerabilities scans resolve them from PATH before downloading),
# and the bundled reference drydock plugins for the target platform.
#
#   docker build -t harbormaster .
#   docker run -p 127.0.0.1:8080:8080 -e HARBORMASTER_AUTH_PASSWORD=... harbormaster

ARG GO_VERSION=1.27.5
ARG NODE_VERSION=22.14.0

# React frontend (frontend/) — built artifacts land in /src/dist
# and are copied into the Go embed tree below.
FROM node:${NODE_VERSION}-alpine AS frontend-builder
WORKDIR /src
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM golang:${GO_VERSION}-alpine AS builder
ARG TARGETOS
ARG TARGETARCH
# Pinned exec-plugin builds (verified resolvable via proxy.golang.org):
# kubelogin's module moved from the dead sigs.k8s.io/kubelogin vanity
# (upstream 404) to github.com/Azure/kubelogin; aws-iam-authenticator
# v0.7.11 is the latest release whose go.mod has no replace directives,
# which `go install pkg@version` rejects (v0.7.12+ pin protobuf via
# replace). Kept above the source copy: independent of the tree, so the
# layer stays cached across code changes. The binaries land in the
# runtime PATH where client-go exec kubeconfigs resolve them.
ARG KUBELOGIN_VERSION=v0.2.22
ARG AWS_IAM_AUTHENTICATOR_VERSION=v0.7.11
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go install -ldflags="-s -w" github.com/Azure/kubelogin@${KUBELOGIN_VERSION} \
 && go install -ldflags="-s -w" sigs.k8s.io/aws-iam-authenticator/cmd/aws-iam-authenticator@${AWS_IAM_AUTHENTICATOR_VERSION}

WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=frontend-builder /src/dist ./frontend/dist
# Builtin app catalog is generated from scripts/apps/apps.yaml (the apps/
# tree is gitignored, not tracked). Online generation downloads the
# real app icons; download failures fall back to generated icons.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go run ./cmd/tools/makebuiltinapps
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go run ./cmd/tools/makebuiltinbundles
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w" -o /out/harbormaster ./cmd/harbormaster
# Plugin builds last: plugin sources change often and must not invalidate
# the main binary layer.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    go run ./cmd/tools/buildplugins \
    -platforms ${TARGETOS:-linux}/${TARGETARCH:-amd64} -out /out/plugins

FROM debian:bookworm-slim AS runtime
ARG TARGETOS
ARG TARGETARCH
ARG KUBECTL_VERSION=v1.35.0
ARG HELM_VERSION=v3.18.4
ARG PLUTO_VERSION=v5.24.7
ARG TRIVY_VERSION=v0.77.0

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl git libvirt-clients \
 && rm -rf /var/lib/apt/lists/*
# libvirt-clients ships virsh, which the bundled libvirt drydock shells out to.

# kubectl + helm (used by app installs and cluster inspection paths) —
# SHA-256 verified against the publisher's .sha256 sidecar files
# (dl.k8s.io and get.helm.sh both publish a bare-hex digest per asset).
RUN curl -fsSL "https://dl.k8s.io/release/${KUBECTL_VERSION}/bin/linux/${TARGETARCH}/kubectl" \
      -o /usr/local/bin/kubectl \
 && curl -fsSL "https://dl.k8s.io/release/${KUBECTL_VERSION}/bin/linux/${TARGETARCH}/kubectl.sha256" \
      -o /tmp/kubectl.sha256 \
 && printf '%s  %s\n' "$(awk '{print $1}' /tmp/kubectl.sha256)" "/usr/local/bin/kubectl" | sha256sum -c - \
 && chmod +x /usr/local/bin/kubectl \
 && rm -f /tmp/kubectl.sha256
RUN HELM_ASSET="helm-${HELM_VERSION}-linux-${TARGETARCH}.tar.gz" \
 && curl -fsSL "https://get.helm.sh/${HELM_ASSET}" -o "/tmp/${HELM_ASSET}" \
 && curl -fsSL "https://get.helm.sh/${HELM_ASSET}.sha256" -o /tmp/helm.sha256 \
 && printf '%s  %s\n' "$(awk '{print $1}' /tmp/helm.sha256)" "/tmp/${HELM_ASSET}" | sha256sum -c - \
 && tar -xzf "/tmp/${HELM_ASSET}" -C /tmp \
 && install -m 0755 "/tmp/linux-${TARGETARCH}/helm" /usr/local/bin/helm \
 && rm -rf "/tmp/linux-${TARGETARCH}" "/tmp/${HELM_ASSET}" /tmp/helm.sha256

# pluto (Update tab scans) — SHA-256 verified against the release
# checksums.txt, same trust model as the in-app downloader. Installed
# on PATH, which the app resolves before its download cache.
RUN PLUTO_ASSET="pluto_${PLUTO_VERSION#v}_linux_${TARGETARCH}.tar.gz" \
 && curl -fsSL "https://github.com/FairwindsOps/pluto/releases/download/${PLUTO_VERSION}/${PLUTO_ASSET}" -o "/tmp/${PLUTO_ASSET}" \
 && curl -fsSL "https://github.com/FairwindsOps/pluto/releases/download/${PLUTO_VERSION}/checksums.txt" -o /tmp/pluto-checksums.txt \
 && (cd /tmp && grep -- "${PLUTO_ASSET}" pluto-checksums.txt | sha256sum -c -) \
 && tar -xzf "/tmp/${PLUTO_ASSET}" -C /tmp pluto \
 && install -m 0755 /tmp/pluto /usr/local/bin/pluto \
 && rm -f "/tmp/${PLUTO_ASSET}" /tmp/pluto-checksums.txt /tmp/pluto

# trivy (Vulnerabilities tab scans) — same verified-PATH approach.
RUN case "${TARGETARCH}" in \
      amd64) TRIVY_ARCH=64bit ;; \
      arm64) TRIVY_ARCH=ARM64 ;; \
      *) echo "unsupported TARGETARCH: ${TARGETARCH}" >&2; exit 1 ;; \
    esac \
 && TRIVY_ASSET="trivy_${TRIVY_VERSION#v}_Linux-${TRIVY_ARCH}.tar.gz" \
 && curl -fsSL "https://github.com/aquasecurity/trivy/releases/download/${TRIVY_VERSION}/${TRIVY_ASSET}" -o "/tmp/${TRIVY_ASSET}" \
 && curl -fsSL "https://github.com/aquasecurity/trivy/releases/download/${TRIVY_VERSION}/trivy_${TRIVY_VERSION#v}_checksums.txt" -o /tmp/trivy-checksums.txt \
 && (cd /tmp && grep -- "${TRIVY_ASSET}" trivy-checksums.txt | sha256sum -c -) \
 && tar -xzf "/tmp/${TRIVY_ASSET}" -C /tmp trivy \
 && install -m 0755 /tmp/trivy /usr/local/bin/trivy \
 && rm -f "/tmp/${TRIVY_ASSET}" /tmp/trivy-checksums.txt /tmp/trivy

COPY --from=builder /out/harbormaster /usr/local/bin/harbormaster
COPY --from=builder /go/bin/kubelogin /go/bin/aws-iam-authenticator /usr/local/bin/
COPY --from=builder /out/plugins /app/plugins
COPY --from=builder /src/apps /app/apps

RUN useradd --system --uid 10001 --home-dir /data harbormaster \
 && mkdir -p /data \
 && chown -R harbormaster:harbormaster /data /app

USER harbormaster
WORKDIR /app
ENV HARBORMASTER_DATA_DIR=/data \
    HARBORMASTER_ADDR=:8080 \
    HOME=/data
VOLUME ["/data"]
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD curl -fs http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["harbormaster"]
CMD ["serve"]
