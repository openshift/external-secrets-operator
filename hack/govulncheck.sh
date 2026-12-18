#!/usr/bin/env bash

set -o nounset
set -o pipefail
set -o errexit

# Script to run govulncheck and filter known vulnerabilities.
# Usage: ./hack/govulncheck.sh <govulncheck_binary> <output_dir>
#
# Arguments:
#   govulncheck_binary: Path to the govulncheck binary
#   output_dir: Directory to store results
#
# Environment variables:
#   ARTIFACT_DIR: If set and directory exists, results are copied there for CI artifact collection

# Known vulnerabilities to ignore (in vendored packages, not operator code).
# Each vulnerability ID has been reviewed and deemed acceptable.
#
## Below vulnerabilities are in the kubernetes package, which impacts the server and not the operator, which is the client.
# - https://pkg.go.dev/vuln/GO-2025-3521 - Kubernetes GitRepo Volume Inadvertent Local Repository Access in k8s.io/kubernetes
# - https://pkg.go.dev/vuln/GO-2025-3547 - Kubernetes kube-apiserver Vulnerable to Race Condition in k8s.io/kubernetes
#
## Below vulnerabilities are in the go packages, which doesn't impact the operator code and requires the fix to be available downstream.
# - https://pkg.go.dev/vuln/GO-2026-4918 - HTTP/2 infinite loop via SETTINGS_MAX_FRAME_SIZE of 0 in net/http, golang.org/x/net
# - https://pkg.go.dev/vuln/GO-2026-4971 - Dial and LookupPort panic on Windows with NUL input in net
# - https://pkg.go.dev/vuln/GO-2026-5026 - x/net/idna: ToUnicode accepts Punycode labels encoding pure ASCII labels
# - https://pkg.go.dev/vuln/GO-2026-5037 - high-CPU VerifyHostname behavior via repeated hostname splitting.
# - https://pkg.go.dev/vuln/GO-2026-5038 - Decoding a maliciously-crafted MIME header containing many invalid encoded-words can consume excessive CPU.
# - https://pkg.go.dev/vuln/GO-2026-5039 - net/textproto package includes its input as part of the error.
# - https://pkg.go.dev/vuln/GO-2026-6859 - HTTP/1 server crash due to MaxBytesReader header race in net/http.
# - https://pkg.go.dev/vuln/GO-2026-6889 - Direct ACME Challenge resources can bypass Issuer DNS01 solver policy in github.com/cert-manager/cert-manager.
# - https://pkg.go.dev/vuln/GO-2026-7049 - HTTPS proxy can observe plaintext HTTP requests in net/http. Fixed in Go 1.26.12; the release-1.2 builder is still rhel-9-golang-1.26-openshift-4.23.
# - https://pkg.go.dev/vuln/GO-2026-7051 - IDNA hostname conversion can consume excessive CPU in net/http and golang.org/x/net. Fixed in Go 1.26.12 and golang.org/x/net v0.64.0; both fixes wait on downstream.
# - https://pkg.go.dev/vuln/GO-2026-7052 - ReverseProxy trailer handling can consume excessive CPU in net/http and golang.org/x/net. Fixed in Go 1.26.12 and golang.org/x/net v0.64.0; both fixes wait on downstream.
# - https://pkg.go.dev/vuln/GO-2026-7138 - YAML anchor expansion can exhaust resources in github.com/go-openapi/swag/yamlutils. Fixed in v0.27.1; the module is pulled transitively by k8s.io/kube-openapi.
KNOWN_VULNS_PATTERN="GO-2025-3521|GO-2025-3547|GO-2026-4918|GO-2026-4971|GO-2026-5026|GO-2026-5037|GO-2026-5038|GO-2026-5039|GO-2026-6859|GO-2026-6889|GO-2026-7049|GO-2026-7051|GO-2026-7052|GO-2026-7138"

GOVULNCHECK_BIN="${1:-}"
OUTPUT_DIR="${2:-}"

if [[ -z "${GOVULNCHECK_BIN}" ]] || [[ -z "${OUTPUT_DIR}" ]]; then
    echo "Usage: $0 <govulncheck_binary> <output_dir>"
    exit 1
fi

RESULTS_FILE="${OUTPUT_DIR}/govulncheck.results"

echo "Running govulncheck vulnerability scan..."
mkdir -p "${OUTPUT_DIR}"

# Run govulncheck and capture output (don't fail on vulnerabilities found)
"${GOVULNCHECK_BIN}" ./... > "${RESULTS_FILE}" 2>&1 || true

# Copy results to ARTIFACT_DIR if in CI environment
if [[ -n "${ARTIFACT_DIR:-}" ]] && [[ -d "${ARTIFACT_DIR}" ]]; then
    cp "${RESULTS_FILE}" "${ARTIFACT_DIR}/"
    echo "Results copied to ${ARTIFACT_DIR}/govulncheck.results"
fi

# Verify govulncheck actually ran successfully
if ! grep -q "pkg.go.dev" "${RESULTS_FILE}"; then
    echo ""
    echo "-- ERROR -- govulncheck may have failed to run"
    echo "Please review ${RESULTS_FILE} for details"
    echo ""
    cat "${RESULTS_FILE}"
    exit 1
fi

echo "Filtering known vulnerabilities and counting new ones..."

# Find new vulnerabilities (not in known list)
if [[ -n "${KNOWN_VULNS_PATTERN}" ]]; then
    new_vulns=$(grep "pkg.go.dev" "${RESULTS_FILE}" | grep -Ev "${KNOWN_VULNS_PATTERN}" || true)
else
    new_vulns=$(grep "pkg.go.dev" "${RESULTS_FILE}" || true)
fi

if [[ -n "${new_vulns}" ]]; then
    reported=$(echo "${new_vulns}" | wc -l)
    echo ""
    echo "-- ERROR -- ${reported} new vulnerabilities reported:"
    echo "${new_vulns}"
    echo ""
    echo "Please review ${RESULTS_FILE} for details"
    echo "To ignore these vulnerabilities, add them to KNOWN_VULNS_PATTERN with valid justification"
    echo ""
    exit 1
else
    echo "✓ Vulnerability scan passed - no new issues found"
fi
