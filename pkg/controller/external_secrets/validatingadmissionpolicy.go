package external_secrets

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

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

// ParseRestrictSecretStoreAuthProviders parses raw as "all", "none", or a comma-separated provider list.
// Empty input is treated as "all".
func ParseRestrictSecretStoreAuthProviders(raw string) (SecretStoreAuthProviderSelection, error) {
	raw = strings.TrimSpace(raw)
	switch {
	case raw == "" || strings.EqualFold(raw, RestrictSecretStoreAuthProvidersDefault):
		return SecretStoreAuthProviderSelection{all: true}, nil
	case strings.EqualFold(raw, RestrictSecretStoreAuthProvidersNone):
		return SecretStoreAuthProviderSelection{none: true}, nil
	}

	known := knownSecretStoreAuthProviders()
	parts := strings.Split(raw, ",")
	selected := make(map[string]struct{}, len(parts))
	unknown := make([]string, 0, len(parts))
	for _, part := range parts {
		name := strings.ToLower(strings.TrimSpace(part))
		switch {
		case name == "":
			return SecretStoreAuthProviderSelection{}, fmt.Errorf("empty secret store auth provider in %q", raw)
		case name == RestrictSecretStoreAuthProvidersDefault || name == RestrictSecretStoreAuthProvidersNone:
			return SecretStoreAuthProviderSelection{}, fmt.Errorf("%q cannot be combined with individual secret store auth providers", name)
		case !known[name]:
			unknown = append(unknown, name)
		default:
			selected[name] = struct{}{}
		}
	}
	if len(unknown) > 0 {
		return SecretStoreAuthProviderSelection{}, fmt.Errorf("unknown secret store auth providers %q; valid values are %q, %q, or %s", strings.Join(unknown, ","), RestrictSecretStoreAuthProvidersDefault, RestrictSecretStoreAuthProvidersNone, secretStoreAuthProviderList())
	}
	return SecretStoreAuthProviderSelection{providers: selected}, nil
}

// FormatRestrictSecretStoreAuthProviders renders selection for logs.
func FormatRestrictSecretStoreAuthProviders(selection SecretStoreAuthProviderSelection) string {
	switch {
	case selection.none:
		return RestrictSecretStoreAuthProvidersNone
	case selection.all || len(selection.providers) == 0:
		return RestrictSecretStoreAuthProvidersDefault
	default:
		return strings.Join(slices.Sorted(maps.Keys(selection.providers)), ",")
	}
}

// createOrApplyValidatingAdmissionPolicies reconciles the static ValidatingAdmissionPolicy
// and ValidatingAdmissionPolicyBinding manifests from bindata. A provider listed in
// --restrict-secretstore-auth-providers is created or updated. none removes every policy.
// A provider left out of a list is removed. Policies are applied before their bindings.
// Both resources are cluster-scoped.
func (r *Reconciler) createOrApplyValidatingAdmissionPolicies(esc *operatorv1alpha1.ExternalSecretsConfig, resourceMetadata common.ResourceMetadata, externalSecretsConfigCreateRecon bool) error {
	for _, asset := range staticValidatingAdmissionPolicyAssets() {
		if !r.secretStoreAuthProviderEnabled(asset.provider) {
			if err := r.removeValidatingAdmissionPolicyAsset(esc, asset); err != nil {
				return err
			}
			continue
		}
		policy := common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(asset.policyAsset))
		common.ApplyResourceMetadata(policy, resourceMetadata)
		if err := r.createOrApplyValidatingAdmissionPolicy(esc, policy, resourceMetadata, externalSecretsConfigCreateRecon); err != nil {
			return err
		}
		binding := common.DecodeValidatingAdmissionPolicyBindingObjBytes(assets.MustAsset(asset.bindingAsset))
		common.ApplyResourceMetadata(binding, resourceMetadata)
		if err := r.createOrApplyValidatingAdmissionPolicyBinding(esc, binding, resourceMetadata, externalSecretsConfigCreateRecon); err != nil {
			return err
		}
	}

	return nil
}

func (r *Reconciler) secretStoreAuthProviderEnabled(provider string) bool {
	selection := r.restrictSecretStoreAuthProviders
	if selection.none {
		return false
	}
	if selection.all || len(selection.providers) == 0 {
		return true
	}
	_, ok := selection.providers[provider]
	return ok
}

func (r *Reconciler) removeValidatingAdmissionPolicyAsset(esc *operatorv1alpha1.ExternalSecretsConfig, asset validatingAdmissionPolicyAsset) error {
	binding := common.DecodeValidatingAdmissionPolicyBindingObjBytes(assets.MustAsset(asset.bindingAsset))
	if err := r.deleteClusterObjectIfExists(esc, binding, &admissionregistrationv1.ValidatingAdmissionPolicyBinding{}, "validating admission policy binding"); err != nil {
		return err
	}
	policy := common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(asset.policyAsset))
	return r.deleteClusterObjectIfExists(esc, policy, &admissionregistrationv1.ValidatingAdmissionPolicy{}, "validating admission policy")
}

func (r *Reconciler) deleteClusterObjectIfExists(esc *operatorv1alpha1.ExternalSecretsConfig, desired, fetched client.Object, kind string) error {
	name := desired.GetName()
	exists, err := r.Exists(r.ctx, client.ObjectKeyFromObject(desired), fetched)
	if err != nil {
		return common.FromClientError(err, "failed to check existence of %s %s", kind, name)
	}
	if !exists {
		r.log.V(4).Info(kind+" already absent", "name", name)
		return nil
	}

	r.log.V(1).Info("removing "+kind, "name", name)
	if err := r.Delete(r.ctx, fetched); err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		return common.FromClientError(err, "failed to delete %s %s", kind, name)
	}
	r.eventRecorder.Eventf(esc, corev1.EventTypeNormal, "Reconciled", "%s %s removed", kind, name)
	return nil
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

	if !exists {
		return r.createWithFallback(policy, resourceMetadata, policyName, esc)
	}

	if externalSecretsConfigCreateRecon {
		r.eventRecorder.Eventf(esc, corev1.EventTypeWarning, "ResourceAlreadyExists", "ValidatingAdmissionPolicy %s already exists", policyName)
	}

	if !common.HasObjectChanged(policy, fetched, &resourceMetadata) {
		r.log.V(4).Info("ValidatingAdmissionPolicy already up-to-date", "name", policyName)
		return nil
	}

	r.log.V(1).Info("ValidatingAdmissionPolicy modified, updating", "name", policyName)
	common.RemoveObsoleteAnnotations(policy, resourceMetadata)
	if err := r.UpdateWithRetry(r.ctx, policy); err != nil {
		return common.FromClientError(err, "failed to update validating admission policy %s", policyName)
	}
	r.eventRecorder.Eventf(esc, corev1.EventTypeNormal, "Reconciled", "ValidatingAdmissionPolicy %s updated", policyName)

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

	if !exists {
		return r.createWithFallback(binding, resourceMetadata, bindingName, esc)
	}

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
