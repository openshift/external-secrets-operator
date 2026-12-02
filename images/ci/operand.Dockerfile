FROM registry.ci.openshift.org/ocp/builder:rhel-9-golang-1.26-openshift-5.0 AS builder

ARG RELEASE_BRANCH=v2.12.0
# all_providers is required: openshift/external-secrets v2.12+ gates each
# provider behind //go:build <provider> || all_providers (e.g. aws). Without it,
# the validating webhook rejects ClusterSecretStore creates with
# "failed to find registered store backend for type: aws".
ARG GO_BUILD_TAGS=strictfipsruntime,openssl,all_providers
ARG SRC_DIR=/go/src/github.com/openshift/external-secrets

ENV GOEXPERIMENT=strictfipsruntime
ENV CGO_ENABLED=1

WORKDIR $SRC_DIR
RUN git clone --depth 1 --branch $RELEASE_BRANCH https://github.com/openshift/external-secrets.git $SRC_DIR
RUN go mod vendor
RUN go build -mod=vendor -tags $GO_BUILD_TAGS -o _output/external-secrets main.go

FROM registry.access.redhat.com/ubi9/ubi-minimal:latest

ARG SRC_DIR=/go/src/github.com/openshift/external-secrets
COPY --from=builder $SRC_DIR/_output/external-secrets /bin/external-secrets

USER 65534:65534

ENTRYPOINT ["/bin/external-secrets"]
