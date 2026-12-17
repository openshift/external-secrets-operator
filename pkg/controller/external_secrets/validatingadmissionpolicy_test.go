package external_secrets

import (
	"context"
	"strings"
	"testing"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	operatorv1alpha1 "github.com/openshift/external-secrets-operator/api/v1alpha1"
	"github.com/openshift/external-secrets-operator/pkg/controller/client/fakes"
	"github.com/openshift/external-secrets-operator/pkg/controller/common"
	"github.com/openshift/external-secrets-operator/pkg/controller/commontest"
	"github.com/openshift/external-secrets-operator/pkg/operator/assets"
)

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
				createCount := m.CreateCallCount()
				for i := range createCount {
					_, obj, _ := m.CreateArgsForCall(i)
					switch created := obj.(type) {
					case *admissionregistrationv1.ValidatingAdmissionPolicy:
						gotPolicies[created.GetName()] = struct{}{}
						if created.GetLabels()[ManagedResourceLabelKey] != ManagedResourceLabelValue {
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
						t.Errorf("unexpected create %T", obj)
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
					t.Errorf("created %d policies and %d bindings", len(gotPolicies), len(gotBindings))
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
				if m.UpdateWithRetryCallCount() != 0 {
					t.Errorf("UpdateWithRetry calls = %d, want 0", m.UpdateWithRetryCallCount())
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
			name: "policy create failure stops reconciliation",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
				m.CreateCalls(func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
					if policy, ok := obj.(*admissionregistrationv1.ValidatingAdmissionPolicy); ok && policy.GetName() == "eso-vault-require-explicit-k8s-auth" {
						return commontest.ErrTestClient
					}
					return nil
				})
			},
			wantErr: "failed to create ValidatingAdmissionPolicy eso-vault-require-explicit-k8s-auth: test client error",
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
				if m.CreateCallCount() == 0 {
					t.Fatal("expected creates")
				}
				_, obj, _ := m.CreateArgsForCall(0)
				if obj.GetAnnotations()["security/policy-type"] != "vap" {
					t.Errorf("annotations = %v", obj.GetAnnotations())
				}
			},
		},
		{
			name:              "only listed providers are created",
			restrictProviders: "vault, gcp, ibm",
			applyRestriction:  true,
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
			},
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				enabled := providerPolicyNames(secretStoreAuthProviderVault, secretStoreAuthProviderGCP, secretStoreAuthProviderIBM)
				if m.DeleteCallCount() != 0 {
					t.Errorf("Delete calls = %d, want 0", m.DeleteCallCount())
				}
				if m.CreateCallCount() != len(enabled)*2 {
					t.Errorf("Create calls = %d, want %d", m.CreateCallCount(), len(enabled)*2)
				}
				for i := range m.CreateCallCount() {
					_, obj, _ := m.CreateArgsForCall(i)
					if _, ok := enabled[obj.GetName()]; !ok {
						t.Errorf("created unlisted provider object %s", obj.GetName())
					}
				}
			},
		},
		{
			name:              "unlisted providers are removed",
			restrictProviders: "Vault,GCP,IBM",
			applyRestriction:  true,
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				enabled := providerPolicyNames(secretStoreAuthProviderVault, secretStoreAuthProviderGCP, secretStoreAuthProviderIBM)
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					if _, ok := enabled[key.Name]; ok {
						return false, nil
					}
					obj.SetName(key.Name)
					return true, nil
				})
			},
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				enabled := providerPolicyNames(secretStoreAuthProviderVault, secretStoreAuthProviderGCP, secretStoreAuthProviderIBM)
				disabled := disabledProviderPolicyNames(enabled)
				if m.CreateCallCount() != len(enabled)*2 {
					t.Errorf("Create calls = %d, want %d", m.CreateCallCount(), len(enabled)*2)
				}
				if m.DeleteCallCount() != len(disabled)*2 {
					t.Errorf("Delete calls = %d, want %d", m.DeleteCallCount(), len(disabled)*2)
				}
				deleted := map[string]int{}
				for i := range m.DeleteCallCount() {
					_, obj, _ := m.DeleteArgsForCall(i)
					if _, ok := disabled[obj.GetName()]; !ok {
						t.Errorf("deleted listed provider object %s", obj.GetName())
					}
					deleted[obj.GetName()]++
				}
				for name := range disabled {
					if deleted[name] != 2 {
						t.Errorf("deleted %s %d times, want policy and binding", name, deleted[name])
					}
				}
			},
		},
		{
			name:              "removing an unlisted provider fails when delete fails",
			restrictProviders: secretStoreAuthProviderVault,
			applyRestriction:  true,
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				enabled := providerPolicyNames(secretStoreAuthProviderVault)
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					if _, ok := enabled[key.Name]; ok {
						return false, nil
					}
					obj.SetName(key.Name)
					return true, nil
				})
				m.DeleteCalls(func(ctx context.Context, obj client.Object, opts ...client.DeleteOption) error {
					return commontest.ErrTestClient
				})
			},
			wantErr: "failed to delete validating admission policy binding eso-akeyless-require-explicit-k8s-auth: test client error",
		},
		{
			name:              "none creates no policies",
			restrictProviders: RestrictSecretStoreAuthProvidersNone,
			applyRestriction:  true,
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
			},
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				if m.CreateCallCount() != 0 || m.DeleteCallCount() != 0 {
					t.Errorf("Create calls = %d, Delete calls = %d, want none", m.CreateCallCount(), m.DeleteCallCount())
				}
			},
		},
		{
			name:              "none removes installed policies",
			restrictProviders: RestrictSecretStoreAuthProvidersNone,
			applyRestriction:  true,
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, key types.NamespacedName, obj client.Object) (bool, error) {
					obj.SetName(key.Name)
					return true, nil
				})
			},
			assert: func(t *testing.T, m *fakes.FakeCtrlClient) {
				t.Helper()
				wantDeletes := len(staticValidatingAdmissionPolicyAssets()) * 2
				if m.CreateCallCount() != 0 {
					t.Errorf("Create calls = %d, want 0", m.CreateCallCount())
				}
				if m.DeleteCallCount() != wantDeletes {
					t.Errorf("Delete calls = %d, want %d", m.DeleteCallCount(), wantDeletes)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testReconciler(t)
			mock := &fakes.FakeCtrlClient{}
			r.CtrlClient = mock
			if tt.applyRestriction {
				parsed, parseErr := ParseRestrictSecretStoreAuthProviders(tt.restrictProviders)
				if parseErr != nil {
					t.Fatalf("parse restriction: %v", parseErr)
				}
				r.restrictSecretStoreAuthProviders = parsed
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
		wantErr  string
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
			name:    "unknown provider",
			raw:     "vault,not-a-provider",
			wantErr: `unknown secret store auth providers "not-a-provider"`,
		},
		{
			name:    "all cannot be combined",
			raw:     "all,vault",
			wantErr: `"all" cannot be combined`,
		},
		{name: "none", raw: "none", wantNone: true},
		{name: "none is case insensitive", raw: " NONE ", wantNone: true},
		{
			name:    "none cannot be combined",
			raw:     "none,vault",
			wantErr: `"none" cannot be combined`,
		},
		{
			name:    "all and none cannot be combined",
			raw:     "all,none",
			wantErr: `"all" cannot be combined`,
		},
		{
			name:    "empty list entry",
			raw:     "vault,,gcp",
			wantErr: "empty secret store auth provider",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ParseRestrictSecretStoreAuthProviders(tt.raw)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want substring %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantAll || tt.wantNone {
				want := RestrictSecretStoreAuthProvidersDefault
				if tt.wantNone {
					want = RestrictSecretStoreAuthProvidersNone
				}
				if FormatRestrictSecretStoreAuthProviders(got) != want {
					t.Fatalf("providers = %s, want %s", FormatRestrictSecretStoreAuthProviders(got), want)
				}
				return
			}
			if FormatRestrictSecretStoreAuthProviders(got) != strings.Join(tt.want, ",") {
				t.Fatalf("providers = %s, want %s", FormatRestrictSecretStoreAuthProviders(got), strings.Join(tt.want, ","))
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

func disabledProviderPolicyNames(enabled map[string]struct{}) map[string]struct{} {
	names := make(map[string]struct{})
	for _, asset := range staticValidatingAdmissionPolicyAssets() {
		name := common.DecodeValidatingAdmissionPolicyObjBytes(assets.MustAsset(asset.policyAsset)).GetName()
		if _, ok := enabled[name]; ok {
			continue
		}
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
