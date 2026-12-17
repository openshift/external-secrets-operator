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
# KNOWN_VULNS_UNTIL (UTC, YYYY-MM-DD): ignores are valid through this date inclusive.
# After it expires, re-run the scan, drop fixed IDs, re-justify remaining ones, and
# advance this date (typically ~2 weeks).
KNOWN_VULNS_UNTIL="2027-01-01"
#
## Below vulnerabilities are in the kubernetes package, which impacts the server and not the operator, which is the client.
# - https://pkg.go.dev/vuln/GO-2025-3521 - Kubernetes GitRepo Volume Inadvertent Local Repository Access in k8s.io/kubernetes
# - https://pkg.go.dev/vuln/GO-2025-3547 - Kubernetes kube-apiserver Vulnerable to Race Condition in k8s.io/kubernetes
#
## Below vulnerabilities are in the go packages, which doesn't impact the operator code and requires the fix to be available downstream.
# - https://pkg.go.dev/vuln/GO-2026-6859 - HTTP/1 server crash due to MaxBytesReader header race in net/http
# - https://pkg.go.dev/vuln/GO-2026-7052 - ReverseProxy trailer CPU use in net/http and golang.org/x/net/http2. Fixed in go1.26.12 and golang.org/x/net v0.64.0. CI builder rhel-9-golang-1.26-openshift-5.0 is still go1.26.10, and the module vendors x/net v0.60.0. Reachable through the controller-runtime client, not an operator reverse proxy.
# - https://pkg.go.dev/vuln/GO-2026-7051 - IDNA hostname CPU use in net/http and golang.org/x/net/idna. Fixed in go1.26.12 and golang.org/x/net v0.64.0. Same toolchain and module versions as GO-2026-7052. Reachable through the Kubernetes HTTP client.
# - https://pkg.go.dev/vuln/GO-2026-7049 - HTTPS proxy can observe a later HTTPS request after a plaintext HTTP request is pooled under the target host. Fixed in go1.26.12. Stdlib only; requires an https:// proxy plus a plaintext request on the same client.
#
KNOWN_VULNS_PATTERN="GO-2025-3521|GO-2025-3547|GO-2026-6859|GO-2026-7052|GO-2026-7051|GO-2026-7049"

GOVULNCHECK_BIN="${1:-}"
OUTPUT_DIR="${2:-}"

if [[ -z "${GOVULNCHECK_BIN}" ]] || [[ -z "${OUTPUT_DIR}" ]]; then
    echo "Usage: $0 <govulncheck_binary> <output_dir>"
    exit 1
fi

today="$(date -u +%Y-%m-%d)"
if [[ "${today}" > "${KNOWN_VULNS_UNTIL}" ]]; then
    echo ""
    echo "-- ERROR -- known-vuln allowlist expired on ${KNOWN_VULNS_UNTIL} (today is ${today} UTC)"
    echo "Re-run govulncheck, remove fixed IDs from KNOWN_VULNS_PATTERN, re-justify any"
    echo "that remain, then set KNOWN_VULNS_UNTIL forward (typically ~2 weeks)."
    echo ""
    exit 1
fi
echo "Known-vuln allowlist valid through ${KNOWN_VULNS_UNTIL} (today ${today} UTC)"

RESULTS_FILE="${OUTPUT_DIR}/govulncheck.results"

# govulncheck is built/run with the local Go toolchain (PATH `go`, or GOTOOLCHAIN).
# Stdlib findings especially depend on that version, so print it for CI/local triage.
echo "Go toolchain: $(command -v go 2>/dev/null || echo 'go not found on PATH')"
go version || {
    echo "-- ERROR -- local go binary is required to interpret govulncheck results"
    exit 1
}
echo "govulncheck binary: ${GOVULNCHECK_BIN}"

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
