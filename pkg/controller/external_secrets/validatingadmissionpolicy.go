package external_secrets

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/go-logr/logr"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"

	operatorv1alpha1 "github.com/openshift/external-secrets-operator/api/v1alpha1"
	"github.com/openshift/external-secrets-operator/pkg/controller/common"
	"github.com/openshift/external-secrets-operator/pkg/operator/assets"
)

// validatingAdmissionPolicyAsset is one provider's ValidatingAdmissionPolicy and its Deny binding.
type validatingAdmissionPolicyAsset struct {
	provider     string
	policyAsset  string
	bindingAsset string
}

// SecretStoreAuthProviderSelection is the parsed --restrict-secretstore-auth-providers value.
// The zero value selects every provider.
type SecretStoreAuthProviderSelection struct {
	all       bool
	none      bool
	providers map[string]struct{}
}

// SetRestrictSecretStoreAuthProviders records which SecretStore auth provider validating
// admission policies are reconciled. The zero value reconciles every provider.
func (r *Reconciler) SetRestrictSecretStoreAuthProviders(providers SecretStoreAuthProviderSelection) {
	r.restrictSecretStoreAuthProviders = providers
}

// ParseRestrictSecretStoreAuthProviders parses raw as "all", "none", or a comma-separated
// provider list. Empty input is treated as "all".
//
// Malformed input is never fatal, since refusing to start the operator over a typo in an
// optional tuning knob is worse than enforcing the safe default: empty entries and unknown
// provider names are dropped, and mixing the "all" or "none" keywords with named providers
// falls back to "all". Every such decision is logged at verbosity 1.
func ParseRestrictSecretStoreAuthProviders(raw string, log logr.Logger) SecretStoreAuthProviderSelection {
	trimmed := strings.TrimSpace(raw)
	switch {
	case trimmed == "" || strings.EqualFold(trimmed, RestrictSecretStoreAuthProvidersDefault):
		return SecretStoreAuthProviderSelection{all: true}
	case strings.EqualFold(trimmed, RestrictSecretStoreAuthProvidersNone):
		return SecretStoreAuthProviderSelection{none: true}
	}

	known := knownSecretStoreAuthProviders()
	parts := strings.Split(trimmed, ",")
	selected := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		name := strings.ToLower(strings.TrimSpace(part))
		switch {
		case name == "":
			log.V(1).Info("ignoring empty entry in secret store auth provider list", "configured", raw)
		case name == RestrictSecretStoreAuthProvidersDefault || name == RestrictSecretStoreAuthProvidersNone:
			log.V(1).Info("secret store auth provider list mixes a keyword with named providers, enforcing policies for every provider",
				"configured", raw, "keyword", name)
			return SecretStoreAuthProviderSelection{all: true}
		case !known[name]:
			log.V(1).Info("ignoring unknown secret store auth provider",
				"configured", raw, "provider", name, "validProviders", secretStoreAuthProviderList())
		default:
			selected[name] = struct{}{}
		}
	}
	if len(selected) == 0 {
		log.V(1).Info("secret store auth provider list named no known provider, enforcing policies for every provider",
			"configured", raw, "validProviders", secretStoreAuthProviderList())
		return SecretStoreAuthProviderSelection{all: true}
	}
	return SecretStoreAuthProviderSelection{providers: selected}
}

// String renders the effective selection, i.e. "all", "none", or the sorted provider list.
func (selection SecretStoreAuthProviderSelection) String() string {
	switch {
	case selection.none:
		return RestrictSecretStoreAuthProvidersNone
	case selection.all || len(selection.providers) == 0:
		return RestrictSecretStoreAuthProvidersDefault
	default:
		return strings.Join(slices.Sorted(maps.Keys(selection.providers)), ",")
	}
}

// auditOnlyValidationActions is the binding action used for a provider that
// --restrict-secretstore-auth-providers does not select. The policy still evaluates every
// SecretStore and generator, and records violations in the audit log and as a warning to
// the client, but admission is not denied.
var auditOnlyValidationActions = []admissionregistrationv1.ValidationAction{admissionregistrationv1.Audit}

// createOrApplyValidatingAdmissionPolicies reconciles the static ValidatingAdmissionPolicy
// and ValidatingAdmissionPolicyBinding manifests from bindata. Both resources are
// cluster-scoped, and a policy is always applied before its binding.
//
// Every provider's policy and binding are installed regardless of the selection;
// --restrict-secretstore-auth-providers only decides how the binding acts. A selected
// provider keeps the manifest's actions (Deny), a deselected one is downgraded to Audit.
// Deselecting therefore stops enforcement without losing visibility, and reselecting is a
// field flip rather than a recreate, so there is no window in which a SecretStore can be
// admitted with no policy evaluating it at all.
func (r *Reconciler) createOrApplyValidatingAdmissionPolicies(esc *operatorv1alpha1.ExternalSecretsConfig, resourceMetadata common.ResourceMetadata, externalSecretsConfigCreateRecon bool) error {
	enforce, audit := r.partitionValidatingAdmissionPolicyAssets()

	for _, asset := range enforce {
		if err := r.reconcileValidatingAdmissionPolicyAsset(esc, asset, nil, resourceMetadata, externalSecretsConfigCreateRecon); err != nil {
			return err
		}
	}

	for _, asset := range audit {
		if err := r.reconcileValidatingAdmissionPolicyAsset(esc, asset, auditOnlyValidationActions, resourceMetadata, externalSecretsConfigCreateRecon); err != nil {
			return err
		}
	}

	return nil
}

// partitionValidatingAdmissionPolicyAssets splits the static assets into the providers to
// enforce and the providers to downgrade to audit. The provider selection is evaluated once
// here rather than per provider: "none" audits everything, "all" (and the zero value)
// enforces everything, and a named list enforces the named providers and audits the rest.
func (r *Reconciler) partitionValidatingAdmissionPolicyAssets() (enforce, audit []validatingAdmissionPolicyAsset) {
	allAssets := staticValidatingAdmissionPolicyAssets()
	selection := r.restrictSecretStoreAuthProviders
	switch {
	case selection.none:
		return nil, allAssets
	case selection.all || len(selection.providers) == 0:
		return allAssets, nil
	}

	enforce = make([]validatingAdmissionPolicyAsset, 0, len(selection.providers))
	audit = make([]validatingAdmissionPolicyAsset, 0, len(allAssets)-len(selection.providers))
	for _, asset := range allAssets {
		if _, ok := selection.providers[asset.provider]; ok {
			enforce = append(enforce, asset)
			continue
		}
		audit = append(audit, asset)
	}
	return enforce, audit
}

// reconcileValidatingAdmissionPolicyAsset applies one provider's policy and binding.
// A nil validationActions keeps the actions the bindata manifest declares.
func (r *Reconciler) reconcileValidatingAdmissionPolicyAsset(
	esc *operatorv1alpha1.ExternalSecretsConfig,
	asset validatingAdmissionPolicyAsset,
	validationActions []admissionregistrationv1.ValidationAction,
	resourceMetadata common.ResourceMetadata,
	externalSecretsConfigCreateRecon bool,
) error {
	policy := common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(asset.policyAsset))
	common.ApplyResourceMetadata(policy, resourceMetadata)
	if err := r.createOrApplyValidatingAdmissionPolicy(esc, policy, resourceMetadata, externalSecretsConfigCreateRecon); err != nil {
		return err
	}

	binding := common.DecodeValidatingAdmissionPolicyBindingObjBytes(assets.MustAsset(asset.bindingAsset))
	if validationActions != nil {
		binding.Spec.ValidationActions = slices.Clone(validationActions)
	}
	common.ApplyResourceMetadata(binding, resourceMetadata)
	return r.createOrApplyValidatingAdmissionPolicyBinding(esc, binding, resourceMetadata, externalSecretsConfigCreateRecon)
}

// staticValidatingAdmissionPolicyAssets returns provider policies in reconcile order.
func staticValidatingAdmissionPolicyAssets() []validatingAdmissionPolicyAsset {
	return []validatingAdmissionPolicyAsset{
		{provider: secretStoreAuthProviderVault, policyAsset: vaultRequireExplicitK8sAuthPolicyAssetName, bindingAsset: vaultRequireExplicitK8sAuthBindingAssetName},
		{provider: secretStoreAuthProviderAkeyless, policyAsset: akeylessRequireExplicitK8sAuthPolicyAssetName, bindingAsset: akeylessRequireExplicitK8sAuthBindingAssetName},
		{provider: secretStoreAuthProviderInfisical, policyAsset: infisicalDenyNamespacedK8sAuthPolicyAssetName, bindingAsset: infisicalDenyNamespacedK8sAuthBindingAssetName},
		{provider: secretStoreAuthProviderIBM, policyAsset: ibmDenyNamespacedContainerAuthPolicyAssetName, bindingAsset: ibmDenyNamespacedContainerAuthBindingAssetName},
		{provider: secretStoreAuthProviderGCP, policyAsset: gcpDenyNamespacedWIFCredConfigPolicyAssetName, bindingAsset: gcpDenyNamespacedWIFCredConfigBindingAssetName},
		{provider: secretStoreAuthProviderKubernetes, policyAsset: kubernetesDenyNamespacedAuthRefPolicyAssetName, bindingAsset: kubernetesDenyNamespacedAuthRefBindingAssetName},
		{provider: secretStoreAuthProviderCRD, policyAsset: crdDenyNamespacedAuthRefPolicyAssetName, bindingAsset: crdDenyNamespacedAuthRefBindingAssetName},
	}
}

func knownSecretStoreAuthProviders() map[string]bool {
	known := make(map[string]bool, len(staticValidatingAdmissionPolicyAssets()))
	for _, asset := range staticValidatingAdmissionPolicyAssets() {
		known[asset.provider] = true
	}
	return known
}

func secretStoreAuthProviderList() string {
	names := make([]string, 0, len(staticValidatingAdmissionPolicyAssets()))
	for _, asset := range staticValidatingAdmissionPolicyAssets() {
		names = append(names, asset.provider)
	}
	return strings.Join(names, ", ")
}

// staticValidatingAdmissionPolicyAssetNames returns bindata assets for ValidatingAdmissionPolicies
// that deny ambient controller-credential use on namespaced SecretStores and generators.
func staticValidatingAdmissionPolicyAssetNames() []string {
	policyAssets := staticValidatingAdmissionPolicyAssets()
	names := make([]string, 0, len(policyAssets))
	for _, asset := range policyAssets {
		names = append(names, asset.policyAsset)
	}
	return names
}

// staticValidatingAdmissionPolicyBindingAssetNames returns the Deny bindings paired with
// staticValidatingAdmissionPolicyAssetNames. Order matches the policy list.
func staticValidatingAdmissionPolicyBindingAssetNames() []string {
	policyAssets := staticValidatingAdmissionPolicyAssets()
	names := make([]string, 0, len(policyAssets))
	for _, asset := range policyAssets {
		names = append(names, asset.bindingAsset)
	}
	return names
}

// createOrApplyValidatingAdmissionPolicy ensures one static ValidatingAdmissionPolicy exists
// and matches the bindata manifest.
func (r *Reconciler) createOrApplyValidatingAdmissionPolicy(esc *operatorv1alpha1.ExternalSecretsConfig, policy *admissionregistrationv1.ValidatingAdmissionPolicy, resourceMetadata common.ResourceMetadata, externalSecretsConfigCreateRecon bool) error {
	policyName := policy.GetName()
	r.log.V(4).Info("Reconciling static validating admission policy", "name", policyName)

	fetched := &admissionregistrationv1.ValidatingAdmissionPolicy{}
	exists, err := r.Exists(r.ctx, client.ObjectKeyFromObject(policy), fetched)
	if err != nil {
		return common.FromClientError(err, "failed to check existence of validating admission policy %s", policyName)
	}

	if exists {
		if externalSecretsConfigCreateRecon {
			r.eventRecorder.Eventf(esc, corev1.EventTypeWarning, "ResourceAlreadyExists", "ValidatingAdmissionPolicy %s already exists", policyName)
		}
		if !common.HasObjectChanged(policy, fetched, &resourceMetadata) {
			r.log.V(4).Info("ValidatingAdmissionPolicy already up-to-date", "name", policyName)
			return nil
		}
		r.log.V(1).Info("ValidatingAdmissionPolicy modified, updating", "name", policyName)
		common.RemoveObsoleteAnnotations(policy, resourceMetadata)
		// Update replaces the live object so foreign-owned spec fields omitted from the
		// manifest are removed. Server-side apply cannot do that for fields owned by
		// another manager.
		if err := r.UpdateWithRetry(r.ctx, policy); err != nil {
			return common.FromClientError(err, "failed to update validating admission policy %s", policyName)
		}
		r.eventRecorder.Eventf(esc, corev1.EventTypeNormal, "Reconciled", "ValidatingAdmissionPolicy %s updated", policyName)
		return nil
	}

	if err := r.applyClusterObject(policy, "validating admission policy", policyName); err != nil {
		return err
	}
	r.eventRecorder.Eventf(esc, corev1.EventTypeNormal, "Reconciled", "ValidatingAdmissionPolicy resource %s created", policyName)
	return nil
}

// applyClusterObject creates a cluster-scoped object with a server-side apply patch.
//
// Create of ValidatingAdmissionPolicies (and their bindings) uses apply instead of
// client.Create because the operator's RBAC for them is narrowed to the individual policy
// names it ships, and the RBAC authorizer only honours resourceNames for requests that
// carry a name in the path — which create requests do not. A named apply patch does, and
// stays unable to install arbitrary admission policies.
//
// Existing objects are updated with UpdateWithRetry instead, so the live spec is replaced
// to match the manifest (including removal of fields another field manager may have added).
//
// Apply also subsumes createWithFallback: a policy that exists on the API server but is
// hidden from the label-filtered cache is reconciled back to the desired state by the same
// call, without a separate AlreadyExists branch through the uncached client.
func (r *Reconciler) applyClusterObject(desired client.Object, kind, name string) error {
	// Apply patches are matched to a type by apiVersion/kind in the request body, and the
	// bindata decoder strips TypeMeta, so it has to be restored here.
	gvk, err := apiutil.GVKForObject(desired, r.Scheme)
	if err != nil {
		return fmt.Errorf("failed to determine GroupVersionKind of %s %s: %w", kind, name, err)
	}
	desired.GetObjectKind().SetGroupVersionKind(gvk)
	// Apply patches must not carry a resourceVersion.
	desired.SetResourceVersion("")

	body, err := json.Marshal(desired)
	if err != nil {
		return fmt.Errorf("failed to marshal %s %s apply patch: %w", kind, name, err)
	}

	if err := r.Patch(r.ctx, desired, client.RawPatch(types.ApplyPatchType, body),
		client.FieldOwner(common.ExternalSecretsOperatorCommonName), client.ForceOwnership); err != nil {
		return common.FromClientError(err, "failed to apply %s %s", kind, name)
	}
	return nil
}

// createOrApplyValidatingAdmissionPolicyBinding ensures one static ValidatingAdmissionPolicyBinding
// exists and matches the bindata manifest.
func (r *Reconciler) createOrApplyValidatingAdmissionPolicyBinding(esc *operatorv1alpha1.ExternalSecretsConfig, binding *admissionregistrationv1.ValidatingAdmissionPolicyBinding, resourceMetadata common.ResourceMetadata, externalSecretsConfigCreateRecon bool) error {
	bindingName := binding.GetName()
	r.log.V(4).Info("Reconciling static validating admission policy binding", "name", bindingName)

	fetched := &admissionregistrationv1.ValidatingAdmissionPolicyBinding{}
	exists, err := r.Exists(r.ctx, client.ObjectKeyFromObject(binding), fetched)
	if err != nil {
		return common.FromClientError(err, "failed to check existence of validating admission policy binding %s", bindingName)
	}

	if exists {
		if externalSecretsConfigCreateRecon {
			r.eventRecorder.Eventf(esc, corev1.EventTypeWarning, "ResourceAlreadyExists", "ValidatingAdmissionPolicyBinding %s already exists", bindingName)
		}
		if !common.HasObjectChanged(binding, fetched, &resourceMetadata) {
			r.log.V(4).Info("ValidatingAdmissionPolicyBinding already up-to-date", "name", bindingName)
			return nil
		}
		r.log.V(1).Info("ValidatingAdmissionPolicyBinding modified, updating", "name", bindingName)
		common.RemoveObsoleteAnnotations(binding, resourceMetadata)
		if err := r.UpdateWithRetry(r.ctx, binding); err != nil {
			return common.FromClientError(err, "failed to update validating admission policy binding %s", bindingName)
		}
		r.eventRecorder.Eventf(esc, corev1.EventTypeNormal, "Reconciled", "ValidatingAdmissionPolicyBinding %s updated", bindingName)
		return nil
	}

	if err := r.applyClusterObject(binding, "validating admission policy binding", bindingName); err != nil {
		return err
	}
	r.eventRecorder.Eventf(esc, corev1.EventTypeNormal, "Reconciled", "ValidatingAdmissionPolicyBinding resource %s created", bindingName)
	return nil
}
