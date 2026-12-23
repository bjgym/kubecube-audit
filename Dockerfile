# Copyright 2021 The KubeCube Authors. All rights reserved.
# Use of this source code is governed by the MIT license
# that can be found in the LICENSE file.

ARG GO_IMAGE=golang:1.16
ARG RUNTIME_IMAGE=alpine:3.13.4

FROM ${GO_IMAGE} as builder

WORKDIR /workspace

COPY . .

# TARGETARCH is set automatically by buildx; a plain native build leaves it
# empty, which makes GOARCH fall back to the build host's architecture.
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH GO111MODULE=on go build -mod=vendor -a -o audit main.go

FROM ${RUNTIME_IMAGE}
WORKDIR /
COPY --from=builder /workspace/audit .

ENTRYPOINT ["/audit"]