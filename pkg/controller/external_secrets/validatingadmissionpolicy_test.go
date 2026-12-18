package external_secrets

import (
	"context"
	"strings"
	"testing"

	"github.com/go-logr/logr"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	operatorv1alpha1 "github.com/openshift/external-secrets-operator/api/v1alpha1"
	"github.com/openshift/external-secrets-operator/pkg/controller/client/fakes"
	"github.com/openshift/external-secrets-operator/pkg/controller/common"
	"github.com/openshift/external-secrets-operator/pkg/controller/commontest"
	"github.com/openshift/external-secrets-operator/pkg/operator/assets"
)

func TestAkeylessPolicyReadsAuthSecretRef(t *testing.T) {
	t.Parallel()

	policy := common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(akeylessRequireExplicitK8sAuthPolicyAssetName))
	var expr string
	for _, variable := range policy.Spec.Variables {
		if variable.Name == "akeylessK8sAuth" {
			expr = variable.Expression
			break
		}
	}
	if expr == "" {
		t.Fatal("akeyless policy is missing the akeylessK8sAuth variable")
	}
	const want = "object.spec.provider.akeyless.authSecretRef.kubernetesAuth"
	if !strings.Contains(expr, want) {
		t.Fatalf("akeylessK8sAuth = %q, want it to read %s", expr, want)
	}
	if strings.Contains(expr, "akeyless.auth.") {
		t.Fatalf("akeylessK8sAuth still reads akeyless.auth, which is not a SecretStore field: %s", expr)
	}
}

func TestCreateOrApplyValidatingAdmissionPolicies(t *testing.T) {
	tests := []struct {
		name                        string
		preReq                      func(*Reconciler, *fakes.FakeCtrlClient)
		updateExternalSecretsConfig func(*operatorv1alpha1.ExternalSecretsConfig)
		recon                       bool
		restrictProviders           string
		applyRestriction            bool
		wantErr                     string
		assert                      func(*testing.T, *fakes.FakeCtrlClient)
	}{
		{
			name: "all static policies and bindings are created",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
			},
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				gotPolicies := map[string]struct{}{}
				gotBindings := map[string]struct{}{}
				for i := range m.PatchCallCount() {
					_, obj, patch, _ := m.PatchArgsForCall(i)
					if patch.Type() != types.ApplyPatchType {
						t.Errorf("patch type = %v, want %v", patch.Type(), types.ApplyPatchType)
					}
					switch created := obj.(type) {
					case *admissionregistrationv1.ValidatingAdmissionPolicy:
						gotPolicies[created.GetName()] = struct{}{}
						if created.APIVersion == "" || created.Kind == "" {
							t.Errorf("policy %s apply patch is missing TypeMeta", created.GetName())
						}
						if created.GetLabels()["app"] != externalsecretsCommonName {
							t.Errorf("policy %s missing managed label", created.GetName())
						}
						if created.GetNamespace() != "" {
							t.Errorf("policy %s is cluster-scoped, got namespace %q", created.GetName(), created.GetNamespace())
						}
						if created.Spec.FailurePolicy == nil || *created.Spec.FailurePolicy != admissionregistrationv1.Fail {
							t.Errorf("policy %s failurePolicy = %v", created.GetName(), created.Spec.FailurePolicy)
						}
						if created.Spec.MatchConstraints == nil || created.Spec.MatchConstraints.MatchPolicy == nil || *created.Spec.MatchConstraints.MatchPolicy != admissionregistrationv1.Equivalent {
							t.Errorf("policy %s matchPolicy = %v", created.GetName(), created.Spec.MatchConstraints)
						} else {
							for _, rule := range created.Spec.MatchConstraints.ResourceRules {
								if rule.Scope == nil || *rule.Scope != admissionregistrationv1.AllScopes {
									t.Errorf("policy %s rule scope = %v", created.GetName(), rule.Scope)
								}
							}
							// The API server defaults both selectors to an empty selector. A manifest
							// that leaves them unset never matches what the server stored, so every
							// reconcile sees drift and rewrites the policy. test/apis covers the
							// round-trip against a real API server; this keeps the fast suite honest
							// when a new provider policy is added.
							if created.Spec.MatchConstraints.NamespaceSelector == nil || created.Spec.MatchConstraints.ObjectSelector == nil {
								t.Errorf("policy %s must set matchConstraints.namespaceSelector and .objectSelector explicitly, got %+v",
									created.GetName(), created.Spec.MatchConstraints)
							}
						}
						if created.GetName() == "eso-vault-require-explicit-k8s-auth" {
							if len(created.Spec.Validations) != 1 || created.Spec.Validations[0].Expression != "!variables.ambient" {
								t.Errorf("vault policy validations = %#v", created.Spec.Validations)
							}
							if len(created.Spec.Variables) != 2 {
								t.Errorf("vault policy variables = %#v", created.Spec.Variables)
							}
						}
					case *admissionregistrationv1.ValidatingAdmissionPolicyBinding:
						gotBindings[created.GetName()] = struct{}{}
						if created.Spec.PolicyName != created.GetName() {
							t.Errorf("binding %s policyName = %q", created.GetName(), created.Spec.PolicyName)
						}
						if len(created.Spec.ValidationActions) != 1 || created.Spec.ValidationActions[0] != admissionregistrationv1.Deny {
							t.Errorf("binding %s validationActions = %v", created.GetName(), created.Spec.ValidationActions)
						}
					default:
						t.Errorf("unexpected apply %T", obj)
					}
				}
				for _, assetName := range staticValidatingAdmissionPolicyAssetNames() {
					name := common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(assetName)).GetName()
					if _, ok := gotPolicies[name]; !ok {
						t.Errorf("policy %s was not created", name)
					}
				}
				for _, assetName := range staticValidatingAdmissionPolicyBindingAssetNames() {
					name := common.DecodeValidatingAdmissionPolicyBindingObjBytes(assets.MustAsset(assetName)).GetName()
					if _, ok := gotBindings[name]; !ok {
						t.Errorf("binding %s was not created", name)
					}
				}
				if len(gotPolicies) != len(staticValidatingAdmissionPolicyAssetNames()) || len(gotBindings) != len(staticValidatingAdmissionPolicyBindingAssetNames()) {
					t.Errorf("applied %d policies and %d bindings", len(gotPolicies), len(gotBindings))
				}
			},
		},
		{
			name: "existing policies and bindings are updated when labels differ",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					switch fetched := obj.(type) {
					case *admissionregistrationv1.ValidatingAdmissionPolicy:
						decoded := common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(policyAssetByName(key.Name)))
						decoded.SetLabels(nil)
						decoded.DeepCopyInto(fetched)
					case *admissionregistrationv1.ValidatingAdmissionPolicyBinding:
						decoded := common.DecodeValidatingAdmissionPolicyBindingObjBytes(assets.MustAsset(bindingAssetByName(key.Name)))
						decoded.SetLabels(nil)
						decoded.DeepCopyInto(fetched)
					}
					return true, nil
				})
			},
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				want := len(staticValidatingAdmissionPolicyAssetNames()) + len(staticValidatingAdmissionPolicyBindingAssetNames())
				if m.UpdateWithRetryCallCount() != want {
					t.Errorf("UpdateWithRetry calls = %d, want %d", m.UpdateWithRetryCallCount(), want)
				}
				if m.CreateCallCount() != 0 || m.PatchCallCount() != 0 {
					t.Errorf("Create calls = %d, Patch calls = %d, want none", m.CreateCallCount(), m.PatchCallCount())
				}
			},
		},
		{
			name: "up-to-date policies and bindings are not updated",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				metadata := testResourceMetadata(commontest.TestExternalSecretsConfig())
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					switch fetched := obj.(type) {
					case *admissionregistrationv1.ValidatingAdmissionPolicy:
						decoded := common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(policyAssetByName(key.Name)))
						common.ApplyResourceMetadata(decoded, metadata)
						decoded.DeepCopyInto(fetched)
					case *admissionregistrationv1.ValidatingAdmissionPolicyBinding:
						decoded := common.DecodeValidatingAdmissionPolicyBindingObjBytes(assets.MustAsset(bindingAssetByName(key.Name)))
						common.ApplyResourceMetadata(decoded, metadata)
						decoded.DeepCopyInto(fetched)
					}
					return true, nil
				})
			},
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				if m.PatchCallCount() != 0 || m.UpdateWithRetryCallCount() != 0 {
					t.Errorf("Patch calls = %d, UpdateWithRetry calls = %d, want 0", m.PatchCallCount(), m.UpdateWithRetryCallCount())
				}
			},
		},
		{
			name: "policy existence check failure stops reconciliation",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					if _, ok := obj.(*admissionregistrationv1.ValidatingAdmissionPolicy); ok {
						return false, commontest.ErrTestClient
					}
					return false, nil
				})
			},
			wantErr: "failed to check existence of validating admission policy eso-vault-require-explicit-k8s-auth: test client error",
		},
		{
			name: "policy apply failure on create stops reconciliation",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
				m.PatchCalls(func(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
					if policy, ok := obj.(*admissionregistrationv1.ValidatingAdmissionPolicy); ok && policy.GetName() == "eso-vault-require-explicit-k8s-auth" {
						return commontest.ErrTestClient
					}
					return nil
				})
			},
			wantErr: "failed to apply validating admission policy eso-vault-require-explicit-k8s-auth: test client error",
		},
		{
			name: "policy update failure stops reconciliation",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					if fetched, ok := obj.(*admissionregistrationv1.ValidatingAdmissionPolicy); ok {
						decoded := common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(vaultRequireExplicitK8sAuthPolicyAssetName))
						decoded.SetLabels(nil)
						decoded.DeepCopyInto(fetched)
					}
					return true, nil
				})
				m.UpdateWithRetryCalls(func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
					if _, ok := obj.(*admissionregistrationv1.ValidatingAdmissionPolicy); ok {
						return commontest.ErrTestClient
					}
					return nil
				})
			},
			wantErr: "failed to update validating admission policy eso-vault-require-explicit-k8s-auth: test client error",
		},
		{
			name: "binding existence check failure is returned after policies",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				metadata := testResourceMetadata(commontest.TestExternalSecretsConfig())
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					switch fetched := obj.(type) {
					case *admissionregistrationv1.ValidatingAdmissionPolicy:
						decoded := common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(policyAssetByName(key.Name)))
						common.ApplyResourceMetadata(decoded, metadata)
						decoded.DeepCopyInto(fetched)
						return true, nil
					case *admissionregistrationv1.ValidatingAdmissionPolicyBinding:
						return false, commontest.ErrTestClient
					}
					return false, nil
				})
			},
			wantErr: "failed to check existence of validating admission policy binding eso-vault-require-explicit-k8s-auth: test client error",
		},
		{
			name: "controller annotations are applied on create",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
			},
			updateExternalSecretsConfig: func(esc *operatorv1alpha1.ExternalSecretsConfig) {
				esc.Spec.ControllerConfig.Annotations = map[string]string{
					"security/policy-type": "vap",
				}
			},
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				if m.PatchCallCount() == 0 {
					t.Fatal("expected applies")
				}
				_, obj, _, _ := m.PatchArgsForCall(0)
				if obj.GetAnnotations()["security/policy-type"] != "vap" {
					t.Errorf("annotations = %v", obj.GetAnnotations())
				}
			},
		},
		{
			name:              "listed providers deny and unlisted providers audit",
			restrictProviders: "vault, gcp, ibm",
			applyRestriction:  true,
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
			},
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				assertValidationActions(t, m,
					providerPolicyNames(secretStoreAuthProviderVault, secretStoreAuthProviderGCP, secretStoreAuthProviderIBM))
			},
		},
		{
			name:              "provider names are matched case insensitively",
			restrictProviders: "Vault,GCP,IBM",
			applyRestriction:  true,
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
			},
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				assertValidationActions(t, m,
					providerPolicyNames(secretStoreAuthProviderVault, secretStoreAuthProviderGCP, secretStoreAuthProviderIBM))
			},
		},
		{
			name:              "a provider dropped from the list is downgraded, never deleted",
			restrictProviders: secretStoreAuthProviderVault,
			applyRestriction:  true,
			preReq:            installedAndEnforcing,
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				if m.DeleteCallCount() != 0 {
					t.Errorf("Delete calls = %d, want 0; a deselected provider must be downgraded, not removed", m.DeleteCallCount())
				}
				// vault is still listed and already enforcing, so only the downgraded
				// bindings are rewritten and no policy changes.
				assertBindingsUpdated(t, m, admissionregistrationv1.Audit, len(staticValidatingAdmissionPolicyAssets())-1)
				for i := range m.UpdateWithRetryCallCount() {
					_, obj, _ := m.UpdateWithRetryArgsForCall(i)
					if obj.GetName() == "eso-vault-require-explicit-k8s-auth" {
						t.Errorf("vault is listed and already enforcing, it must not be rewritten")
					}
				}
			},
		},
		{
			name:              "an audited provider is restored to deny when it is listed again",
			restrictProviders: RestrictSecretStoreAuthProvidersDefault,
			applyRestriction:  true,
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				installedWithBindingAction(m, admissionregistrationv1.Audit)
			},
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				assertBindingsUpdated(t, m, admissionregistrationv1.Deny, len(staticValidatingAdmissionPolicyAssets()))
			},
		},
		{
			name:              "none audits every provider instead of removing it",
			restrictProviders: RestrictSecretStoreAuthProvidersNone,
			applyRestriction:  true,
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
			},
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				if m.DeleteCallCount() != 0 {
					t.Errorf("Delete calls = %d, want 0", m.DeleteCallCount())
				}
				assertValidationActions(t, m, map[string]struct{}{})
			},
		},
		{
			name:              "none downgrades already installed policies",
			restrictProviders: RestrictSecretStoreAuthProvidersNone,
			applyRestriction:  true,
			preReq:            installedAndEnforcing,
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				if m.DeleteCallCount() != 0 {
					t.Errorf("Delete calls = %d, want 0", m.DeleteCallCount())
				}
				assertBindingsUpdated(t, m, admissionregistrationv1.Audit, len(staticValidatingAdmissionPolicyAssets()))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testReconciler(t)
			mock := &fakes.FakeCtrlClient{}
			r.CtrlClient = mock
			if tt.applyRestriction {
				r.restrictSecretStoreAuthProviders = ParseRestrictSecretStoreAuthProviders(tt.restrictProviders, logr.Discard())
			}
			if tt.preReq != nil {
				tt.preReq(r, mock)
			}

			esc := commontest.TestExternalSecretsConfig()
			if tt.updateExternalSecretsConfig != nil {
				tt.updateExternalSecretsConfig(esc)
			}

			err := r.createOrApplyValidatingAdmissionPolicies(esc, testResourceMetadata(esc), tt.recon)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Errorf("Expected error: %v, got: %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Unexpected error: %v", err)
			}
			if tt.assert != nil {
				tt.assert(t, mock)
			}
		})
	}
}

func TestParseRestrictSecretStoreAuthProviders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		raw      string
		wantAll  bool
		wantNone bool
		want     []string
	}{
		{name: "empty is all", raw: "  ", wantAll: true},
		{name: "all", raw: "all", wantAll: true},
		{name: "all is case insensitive", raw: "ALL", wantAll: true},
		{
			name: "comma separated providers",
			raw:  "vault, gcp, ibm",
			want: []string{secretStoreAuthProviderGCP, secretStoreAuthProviderIBM, secretStoreAuthProviderVault},
		},
		{
			name: "mixed case providers",
			raw:  "Vault,GCP,IBM",
			want: []string{secretStoreAuthProviderGCP, secretStoreAuthProviderIBM, secretStoreAuthProviderVault},
		},
		{
			name: "unknown provider is ignored",
			raw:  "vault,not-a-provider",
			want: []string{secretStoreAuthProviderVault},
		},
		{
			name:    "only unknown providers falls back to all",
			raw:     "not-a-provider,also-not-a-provider",
			wantAll: true,
		},
		{
			name:    "crd is unknown on this branch",
			raw:     "crd",
			wantAll: true,
		},
		{
			name:    "all combined with a provider falls back to all",
			raw:     "all,vault",
			wantAll: true,
		},
		{name: "none", raw: "none", wantNone: true},
		{name: "none is case insensitive", raw: " NONE ", wantNone: true},
		{
			name:    "none combined with a provider falls back to all",
			raw:     "none,vault",
			wantAll: true,
		},
		{
			name:    "all and none combined falls back to all",
			raw:     "all,none",
			wantAll: true,
		},
		{
			name: "empty list entry is ignored",
			raw:  "vault,,gcp",
			want: []string{secretStoreAuthProviderGCP, secretStoreAuthProviderVault},
		},
		{
			name:    "only empty list entries falls back to all",
			raw:     " , ",
			wantAll: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ParseRestrictSecretStoreAuthProviders(tt.raw, logr.Discard())
			want := strings.Join(tt.want, ",")
			switch {
			case tt.wantAll:
				want = RestrictSecretStoreAuthProvidersDefault
			case tt.wantNone:
				want = RestrictSecretStoreAuthProvidersNone
			}
			if got.String() != want {
				t.Fatalf("providers = %s, want %s", got, want)
			}
		})
	}
}

func providerPolicyNames(providers ...string) map[string]struct{} {
	selected := make(map[string]struct{}, len(providers))
	for _, provider := range providers {
		selected[provider] = struct{}{}
	}
	names := make(map[string]struct{})
	for _, asset := range staticValidatingAdmissionPolicyAssets() {
		if _, ok := selected[asset.provider]; !ok {
			continue
		}
		name := common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(asset.policyAsset)).GetName()
		names[name] = struct{}{}
	}
	return names
}

func policyAssetByName(name string) string {
	for _, assetName := range staticValidatingAdmissionPolicyAssetNames() {
		if common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(assetName)).GetName() == name {
			return assetName
		}
	}
	panic("no validating admission policy asset for " + name)
}

func bindingAssetByName(name string) string {
	for _, assetName := range staticValidatingAdmissionPolicyBindingAssetNames() {
		if common.DecodeValidatingAdmissionPolicyBindingObjBytes(assets.MustAsset(assetName)).GetName() == name {
			return assetName
		}
	}
	panic("no validating admission policy binding asset for " + name)
}

// installedWithBindingAction stubs Exists so every policy and binding already exists and
// matches bindata, with the bindings using action.
func installedWithBindingAction(m *fakes.FakeCtrlClient, action admissionregistrationv1.ValidationAction) {
	metadata := testResourceMetadata(commontest.TestExternalSecretsConfig())
	m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
		switch fetched := obj.(type) {
		case *admissionregistrationv1.ValidatingAdmissionPolicy:
			decoded := common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(policyAssetByName(key.Name)))
			common.ApplyResourceMetadata(decoded, metadata)
			decoded.DeepCopyInto(fetched)
		case *admissionregistrationv1.ValidatingAdmissionPolicyBinding:
			decoded := common.DecodeValidatingAdmissionPolicyBindingObjBytes(assets.MustAsset(bindingAssetByName(key.Name)))
			common.ApplyResourceMetadata(decoded, metadata)
			decoded.Spec.ValidationActions = []admissionregistrationv1.ValidationAction{action}
			decoded.DeepCopyInto(fetched)
		}
		return true, nil
	})
}

// installedAndEnforcing is the steady state after a reconcile with the default selection:
// every policy and binding exists, matches bindata, and denies.
func installedAndEnforcing(_ *Reconciler, m *fakes.FakeCtrlClient) {
	installedWithBindingAction(m, admissionregistrationv1.Deny)
}

// assertBindingsUpdated checks that exactly wantUpdates objects were updated via
// UpdateWithRetry, that all of them are bindings, and that each carries action as its
// only validation action.
func assertBindingsUpdated(t *testing.T, m *fakes.FakeCtrlClient, action admissionregistrationv1.ValidationAction, wantUpdates int) {
	t.Helper()
	if m.UpdateWithRetryCallCount() != wantUpdates {
		t.Errorf("UpdateWithRetry calls = %d, want %d", m.UpdateWithRetryCallCount(), wantUpdates)
	}
	if m.PatchCallCount() != 0 {
		t.Errorf("Patch calls = %d, want 0 on update path", m.PatchCallCount())
	}
	for i := range m.UpdateWithRetryCallCount() {
		_, obj, _ := m.UpdateWithRetryArgsForCall(i)
		binding, ok := obj.(*admissionregistrationv1.ValidatingAdmissionPolicyBinding)
		if !ok {
			t.Errorf("unexpected update of %T %s, only bindings should change", obj, obj.GetName())
			continue
		}
		if len(binding.Spec.ValidationActions) != 1 || binding.Spec.ValidationActions[0] != action {
			t.Errorf("binding %s validationActions = %v, want [%s]", binding.GetName(), binding.Spec.ValidationActions, action)
		}
	}
}

// assertValidationActions checks that every provider's policy and binding were applied, and
// that a binding denies when its name is in enforced and audits otherwise.
func assertValidationActions(t *testing.T, m *fakes.FakeCtrlClient, enforced map[string]struct{}) {
	t.Helper()
	wantApplies := len(staticValidatingAdmissionPolicyAssets()) * 2
	if m.PatchCallCount() != wantApplies {
		t.Errorf("Patch calls = %d, want %d", m.PatchCallCount(), wantApplies)
	}

	applied := make(map[string]admissionregistrationv1.ValidationAction, len(enforced))
	for i := range m.PatchCallCount() {
		_, obj, _, _ := m.PatchArgsForCall(i)
		binding, ok := obj.(*admissionregistrationv1.ValidatingAdmissionPolicyBinding)
		if !ok {
			continue
		}
		if len(binding.Spec.ValidationActions) != 1 {
			t.Errorf("binding %s validationActions = %v, want exactly one", binding.GetName(), binding.Spec.ValidationActions)
			continue
		}
		applied[binding.GetName()] = binding.Spec.ValidationActions[0]
	}

	for _, asset := range staticValidatingAdmissionPolicyAssets() {
		name := common.DecodeValidatingAdmissionPolicyBindingObjBytes(assets.MustAsset(asset.bindingAsset)).GetName()
		want := admissionregistrationv1.Audit
		if _, ok := enforced[name]; ok {
			want = admissionregistrationv1.Deny
		}
		got, ok := applied[name]
		if !ok {
			t.Errorf("binding %s was not applied", name)
			continue
		}
		if got != want {
			t.Errorf("binding %s validationActions = [%s], want [%s]", name, got, want)
		}
	}
}
