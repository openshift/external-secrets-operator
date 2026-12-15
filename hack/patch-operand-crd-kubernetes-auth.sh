#!/usr/bin/env bash

# Injects CEL validation rules into the upstream-sourced operand CRDs, requiring
# every Kubernetes-auth stanza to name an explicit token source.
#
# Background (CVE-2026-133354): the upstream external-secrets providers that
# authenticate with a Kubernetes ServiceAccount JWT treat both `secretRef` and
# `serviceAccountRef` as optional, and fall back to the token bound to the
# operand controller itself when neither is set. Combined with a tenant-supplied
# `server` address, a namespace-scoped `edit` user can make the controller POST
# its own cluster-wide ServiceAccount token to an attacker-controlled endpoint.
#
# The rules added here are the CRD-schema equivalent of the ValidatingAdmission-
# Policy published in the KCS article: they reject such a resource at the API
# server, so the controller never reconciles it and never leaks its token.
#
# Only the namespaced CRDs are patched. The cluster-scoped kinds
# (ClusterSecretStore, ClusterGenerator) are not reachable by a namespace-scoped
# tenant in the first place, so they need no schema-level guard.
#
# The OpenBao provider needs no patch either: upstream already ships an
# equivalent "exactly one of [serviceAccountRef secretRef]" rule on its
# kubernetes stanza.
#
# This runs as part of hack/update-external-secrets-manifests.sh, which wipes and
# re-renders config/crd/bases/customresourcedefinition_* from the upstream helm
# chart, so the patch must be re-applied on every operand bump.

set -o nounset
set -o pipefail
set -o errexit

YQ=${YQ:-./bin/yq}
CRD_PATH=${CRD_PATH:-config/crd/bases}

# Validation rule shared by every patched stanza.
RULE='has(self.serviceAccountRef) || has(self.secretRef)'

# <crd file>|<yq path, relative to a version's openAPIV3Schema>|<provider name for the message>
#
# Paths are evaluated against every entry in .spec.versions[]; a version that
# does not define the provider is skipped, but a file in which no version at all
# defines it is an error, since that means the upstream schema moved.
PATCH_TARGETS=(
	"customresourcedefinition_secretstores.external-secrets.io.yml|.properties.spec.properties.provider.properties.vault.properties.auth.properties.kubernetes|Vault"
	"customresourcedefinition_secretstores.external-secrets.io.yml|.properties.spec.properties.provider.properties.akeyless.properties.authSecretRef.properties.kubernetesAuth|Akeyless"
	"customresourcedefinition_vaultdynamicsecrets.generators.external-secrets.io.yml|.properties.spec.properties.provider.properties.auth.properties.kubernetes|Vault"
)

patched=0
for target in "${PATCH_TARGETS[@]}"; do
	IFS='|' read -r file schema_path provider <<<"${target}"
	manifest="${CRD_PATH}/${file}"

	if [[ ! -f ${manifest} ]]; then
		echo >&2 "error: ${manifest} not found"
		exit 1
	fi

	message="${provider} kubernetes auth must set serviceAccountRef or secretRef, otherwise the external-secrets controller authenticates with its own ServiceAccount token."

	matched=0
	version_count=$(${YQ} e '.spec.versions | length' "${manifest}")
	for ((i = 0; i < version_count; i++)); do
		stanza=".spec.versions[${i}].schema.openAPIV3Schema${schema_path}"

		# Only patch stanzas the upstream schema actually defines; assigning into
		# a missing path would materialise a bogus sub-schema.
		if [[ $(${YQ} e "${stanza} | tag" "${manifest}") != "!!map" ]]; then
			continue
		fi

		# Replace a previously injected copy of the rule rather than appending to
		# it, so the patch stays idempotent, and keep any upstream rules intact.
		RULE="${RULE}" MESSAGE="${message}" ${YQ} e -i "
			${stanza}.x-kubernetes-validations =
				[(${stanza}.x-kubernetes-validations // [])[]
					| select(.rule != strenv(RULE))]
				+ [{\"rule\": strenv(RULE), \"message\": strenv(MESSAGE)}]
		" "${manifest}"

		matched=$((matched + 1))
	done

	if [[ ${matched} -eq 0 ]]; then
		echo >&2 "error: no schema matched ${schema_path} in ${manifest}; the upstream CRD layout changed and this patch must be updated"
		exit 1
	fi

	echo "  ${file}: ${provider} (${matched} version(s))"
	patched=$((patched + matched))
done

echo "---- Patched ${patched} kubernetes-auth stanza(s) with CEL token-source validation ----"
