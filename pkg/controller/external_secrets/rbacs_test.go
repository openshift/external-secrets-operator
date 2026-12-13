package external_secrets

import (
	"context"
	"slices"
	"testing"

	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	operatorv1alpha1 "github.com/openshift/external-secrets-operator/api/v1alpha1"
	"github.com/openshift/external-secrets-operator/pkg/controller/client/fakes"
	"github.com/openshift/external-secrets-operator/pkg/controller/common"
	"github.com/openshift/external-secrets-operator/pkg/controller/commontest"
)

func TestCreateOrApplyRBACResource(t *testing.T) {
	tests := []struct {
		name                        string
		preReq                      func(*Reconciler, *fakes.FakeCtrlClient)
		updateExternalSecretsConfig func(*operatorv1alpha1.ExternalSecretsConfig)
		wantErr                     string
	}{
		{
			name: "clusterrole reconciliation fails while checking if exists",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, obj client.Object) (bool, error) {
					if _, ok := obj.(*rbacv1.ClusterRole); ok {
						return false, commontest.ErrTestClient
					}
					return true, nil
				})
			},
			updateExternalSecretsConfig: func(esc *operatorv1alpha1.ExternalSecretsConfig) {
				esc.Spec = operatorv1alpha1.ExternalSecretsConfigSpec{
					ControllerConfig: operatorv1alpha1.ControllerConfig{},
				}
			},
			wantErr: `failed to check external-secrets-controller clusterrole resource already exists: test client error`,
		},
		{
			name: "clusterrolebindings reconciliation fails while checking if exists",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, obj client.Object) (bool, error) {
					if _, ok := obj.(*rbacv1.ClusterRoleBinding); ok {
						return false, commontest.ErrTestClient
					}
					return true, nil
				})
			},
			wantErr: `failed to check external-secrets-controller clusterrolebinding resource already exists: test client error`,
		},
		{
			name: "role reconciliation fails while checking if exists",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, obj client.Object) (bool, error) {
					if _, ok := obj.(*rbacv1.Role); ok {
						return false, commontest.ErrTestClient
					}
					return true, nil
				})
			},
			wantErr: `failed to check external-secrets/external-secrets-leaderelection role resource already exists: test client error`,
		},
		{
			name: "rolebindings reconciliation fails while checking if exists",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, obj client.Object) (bool, error) {
					if _, ok := obj.(*rbacv1.RoleBinding); ok {
						return false, commontest.ErrTestClient
					}
					return true, nil
				})
			},
			wantErr: `failed to check external-secrets/external-secrets-leaderelection rolebinding resource already exists: test client error`,
		},
		{
			name: "clusterrolebindings reconciliation updating to desired state fails",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, object client.Object) (bool, error) {
					if o, ok := object.(*rbacv1.ClusterRoleBinding); ok {
						clusterRoleBinding := testClusterRoleBinding(controllerClusterRoleBindingAssetName)
						clusterRoleBinding.Labels = nil
						clusterRoleBinding.DeepCopyInto(o)
					}
					return true, nil
				})
				m.UpdateWithRetryCalls(func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
					if _, ok := obj.(*rbacv1.ClusterRoleBinding); ok {
						return commontest.ErrTestClient
					}
					return nil
				})
			},
			wantErr: `failed to update external-secrets-controller clusterrolebinding resource: test client error`,
		},
		{
			name: "clusterrolebindings reconciliation updating to desired state successful",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, object client.Object) (bool, error) {
					if o, ok := object.(*rbacv1.ClusterRoleBinding); ok {
						clusterRoleBinding := testClusterRoleBinding(controllerClusterRoleBindingAssetName)
						clusterRoleBinding.Labels = nil
						clusterRoleBinding.DeepCopyInto(o)
					}
					return true, nil
				})
			},
		},
		{
			name: "cert-controller clusterrolebindings reconciliation creation fails",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, object client.Object) (bool, error) {
					if _, ok := object.(*rbacv1.ClusterRoleBinding); ok {
						return false, nil
					}
					return true, nil
				})
				m.CreateCalls(func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
					if _, ok := obj.(*rbacv1.ClusterRoleBinding); ok {
						if obj.GetName() == testClusterRoleBinding(certControllerClusterRoleBindingAssetName).GetName() {
							return commontest.ErrTestClient
						}
					}
					return nil
				})
			},
			wantErr: `failed to create ClusterRoleBinding external-secrets-cert-controller: test client error`,
		},
		{
			name: "clusterrole reconciliation updating to desired state fails",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, object client.Object) (bool, error) {
					if o, ok := object.(*rbacv1.ClusterRole); ok {
						clusterRole := testClusterRole(controllerClusterRoleAssetName)
						clusterRole.Labels = nil
						clusterRole.DeepCopyInto(o)
					}
					return true, nil
				})
				m.UpdateWithRetryCalls(func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
					if _, ok := obj.(*rbacv1.ClusterRole); ok {
						return commontest.ErrTestClient
					}
					return nil
				})
			},
			wantErr: `failed to update external-secrets-controller clusterrole resource: test client error`,
		},
		{
			name: "cert-controller clusterrole reconciliation creation fails",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, object client.Object) (bool, error) {
					if _, ok := object.(*rbacv1.ClusterRole); ok {
						return false, nil
					}
					return true, nil
				})
				m.CreateCalls(func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
					if _, ok := obj.(*rbacv1.ClusterRole); ok {
						if obj.GetName() == testClusterRoleBinding(certControllerClusterRoleBindingAssetName).GetName() {
							return commontest.ErrTestClient
						}
					}
					return nil
				})
			},
			wantErr: `failed to create ClusterRole external-secrets-cert-controller: test client error`,
		},
		{
			name: "role reconciliation updating to desired state fails",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, object client.Object) (bool, error) {
					if o, ok := object.(*rbacv1.Role); ok {
						role := testRole(controllerRoleLeaderElectionAssetName)
						role.Labels = nil
						role.DeepCopyInto(o)
					}
					return true, nil
				})
				m.UpdateWithRetryCalls(func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
					if _, ok := obj.(*rbacv1.Role); ok {
						return commontest.ErrTestClient
					}
					return nil
				})
			},
			wantErr: `failed to update external-secrets/external-secrets-leaderelection role resource: test client error`,
		},
		{
			name: "role reconciliation creation fails",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, object client.Object) (bool, error) {
					if _, ok := object.(*rbacv1.Role); ok {
						return false, nil
					}
					return true, nil
				})
				m.CreateCalls(func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
					if _, ok := obj.(*rbacv1.Role); ok {
						return commontest.ErrTestClient
					}
					return nil
				})
			},
			wantErr: `failed to create Role external-secrets/external-secrets-leaderelection: test client error`,
		},
		{
			name: "rolebindings reconciliation updating to desired state fails",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, object client.Object) (bool, error) {
					if o, ok := object.(*rbacv1.RoleBinding); ok {
						role := testRoleBinding(controllerRoleBindingLeaderElectionAssetName)
						role.Labels = nil
						role.DeepCopyInto(o)
					}
					return true, nil
				})
				m.UpdateWithRetryCalls(func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
					if _, ok := obj.(*rbacv1.RoleBinding); ok {
						return commontest.ErrTestClient
					}
					return nil
				})
			},
			wantErr: `failed to update external-secrets/external-secrets-leaderelection rolebinding resource: test client error`,
		},
		{
			name: "rolebindings reconciliation creation fails",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, object client.Object) (bool, error) {
					if _, ok := object.(*rbacv1.RoleBinding); ok {
						return false, nil
					}
					return true, nil
				})
				m.CreateCalls(func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
					if _, ok := obj.(*rbacv1.RoleBinding); ok {
						return commontest.ErrTestClient
					}
					return nil
				})
			},
			wantErr: `failed to create RoleBinding external-secrets/external-secrets-leaderelection: test client error`,
		},
		{
			name: "clusterroles creation successful",
			updateExternalSecretsConfig: func(esc *operatorv1alpha1.ExternalSecretsConfig) {
				esc.Spec = operatorv1alpha1.ExternalSecretsConfigSpec{
					ControllerConfig: operatorv1alpha1.ControllerConfig{
						CertProvider: &operatorv1alpha1.CertProvidersConfig{
							CertManager: &operatorv1alpha1.CertManagerConfig{
								Mode: operatorv1alpha1.Enabled,
							},
						},
					},
				}
			},
		},
		{
			name: "clusterrolebindings creation successful",
			updateExternalSecretsConfig: func(esc *operatorv1alpha1.ExternalSecretsConfig) {
				esc.Spec = operatorv1alpha1.ExternalSecretsConfigSpec{
					ControllerConfig: operatorv1alpha1.ControllerConfig{
						CertProvider: &operatorv1alpha1.CertProvidersConfig{
							CertManager: &operatorv1alpha1.CertManagerConfig{
								Mode: operatorv1alpha1.Enabled,
							},
						},
					},
				}
			},
		},
		{
			name: "roles creation successful",
		},
		{
			name: "rolebindings creation successful",
		},
		{
			name: "clusterrole with custom annotations applied successfully",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
				m.CreateCalls(func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
					if cr, ok := obj.(*rbacv1.ClusterRole); ok {
						// Verify annotations are applied
						if cr.Annotations == nil {
							t.Errorf("expected ClusterRole annotations to be set, got nil")
							return nil
						}
						if cr.Annotations["rbac/managed-by"] != "operator" {
							t.Errorf("expected annotation 'rbac/managed-by'='operator', got '%s'",
								cr.Annotations["rbac/managed-by"])
						}
					}
					return nil
				})
			},
			updateExternalSecretsConfig: func(esc *operatorv1alpha1.ExternalSecretsConfig) {
				esc.Spec.ControllerConfig.Annotations = map[string]string{
					"rbac/managed-by": "operator",
					"team/owner":      "platform",
				}
			},
		},
		{
			name: "clusterrolebinding with custom annotations applied successfully",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
				m.CreateCalls(func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
					if crb, ok := obj.(*rbacv1.ClusterRoleBinding); ok {
						// Verify annotations are applied
						if crb.Annotations == nil {
							t.Errorf("expected ClusterRoleBinding annotations to be set, got nil")
							return nil
						}
						if crb.Annotations["binding/type"] != "cluster" {
							t.Errorf("expected annotation 'binding/type'='cluster'")
						}
					}
					return nil
				})
			},
			updateExternalSecretsConfig: func(esc *operatorv1alpha1.ExternalSecretsConfig) {
				esc.Spec.ControllerConfig.Annotations = map[string]string{
					"binding/type": "cluster",
				}
			},
		},
		{
			name: "role with custom annotations applied successfully",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
				m.CreateCalls(func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
					if role, ok := obj.(*rbacv1.Role); ok {
						// Verify annotations are applied
						if role.Annotations == nil {
							t.Errorf("expected Role annotations to be set, got nil")
							return nil
						}
						if role.Annotations["role/purpose"] != "leader-election" {
							t.Errorf("expected annotation 'role/purpose'='leader-election'")
						}
					}
					return nil
				})
			},
			updateExternalSecretsConfig: func(esc *operatorv1alpha1.ExternalSecretsConfig) {
				esc.Spec.ControllerConfig.Annotations = map[string]string{
					"role/purpose": "leader-election",
				}
			},
		},
		{
			name: "rolebinding with custom annotations applied successfully",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
				m.CreateCalls(func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
					if rb, ok := obj.(*rbacv1.RoleBinding); ok {
						// Verify annotations are applied
						if rb.Annotations == nil {
							t.Errorf("expected RoleBinding annotations to be set, got nil")
							return nil
						}
						if rb.Annotations["binding/scope"] != "namespace" {
							t.Errorf("expected annotation 'binding/scope'='namespace'")
						}
					}
					return nil
				})
			},
			updateExternalSecretsConfig: func(esc *operatorv1alpha1.ExternalSecretsConfig) {
				esc.Spec.ControllerConfig.Annotations = map[string]string{
					"binding/scope": "namespace",
				}
			},
		},
		{
			name: "rbac resources track managed annotations",
			preReq: func(r *Reconciler, m *fakes.FakeCtrlClient) {
				m.ExistsCalls(func(ctx context.Context, ns types.NamespacedName, obj client.Object) (bool, error) {
					return false, nil
				})
				m.CreateCalls(func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
					switch obj.(type) {
					case *rbacv1.ClusterRole, *rbacv1.ClusterRoleBinding, *rbacv1.Role, *rbacv1.RoleBinding:
						// Verify all annotations from spec are present
						annotations := obj.(client.Object).GetAnnotations()
						if annotations["allowed-rbac"] != "value" {
							t.Errorf("expected 'allowed-rbac' annotation")
						}
					}
					return nil
				})
			},
			updateExternalSecretsConfig: func(esc *operatorv1alpha1.ExternalSecretsConfig) {
				esc.Spec.ControllerConfig.Annotations = map[string]string{
					"allowed-rbac": "value",
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := testReconciler(t)

			mock := &fakes.FakeCtrlClient{}
			if tt.preReq != nil {
				tt.preReq(r, mock)
			}
			r.CtrlClient = mock

			esc := commontest.TestExternalSecretsConfig()
			if tt.updateExternalSecretsConfig != nil {
				tt.updateExternalSecretsConfig(esc)
			}

			err := r.createOrApplyRBACResource(esc, testResourceMetadata(esc), true)
			if (tt.wantErr != "" || err != nil) && (err == nil || err.Error() != tt.wantErr) {
				t.Errorf("createOrApplyRBACResource() err: %v, wantErr: %v", err, tt.wantErr)
			}
		})
	}
}

func TestCertControllerWebhookSecretRBAC(t *testing.T) {
	t.Parallel()

	wantRule := rbacv1.PolicyRule{
		APIGroups:     []string{""},
		Resources:     []string{"secrets"},
		ResourceNames: []string{webhookTLSSecretName},
		Verbs:         []string{"get", "update", "patch"},
	}

	t.Run("clusterrole does not grant secrets", func(t *testing.T) {
		t.Parallel()

		clusterRole := testClusterRole(certControllerClusterRoleAssetName)
		if rules := secretPolicyRules(clusterRole.Rules); len(rules) != 0 {
			t.Fatalf("cert-controller ClusterRole grants secrets: %#v", rules)
		}

		// An upgraded cluster still has the upstream cluster-wide secrets rules.
		// Rule drift must be detected so reconcile replaces the ClusterRole.
		broad := clusterRole.DeepCopy()
		broad.Rules = append(broad.Rules, rbacv1.PolicyRule{
			APIGroups: []string{""},
			Resources: []string{"secrets"},
			Verbs:     []string{"get", "list", "watch"},
		})
		if !common.HasObjectChanged(clusterRole, broad, &common.ResourceMetadata{}) {
			t.Fatal("expected cluster-wide secrets rules to be detected as drift")
		}
	})

	t.Run("namespaced role is limited to the webhook secret", func(t *testing.T) {
		t.Parallel()

		secret := testSecret(webhookTLSSecretAssetName)
		if secret.Name != webhookTLSSecretName || secret.Namespace != OperandDefaultNamespace {
			t.Fatalf("webhook TLS secret is %s/%s, want %s/%s", secret.Namespace, secret.Name, OperandDefaultNamespace, webhookTLSSecretName)
		}

		role := testRole(certControllerRoleAssetName)
		if role.Namespace != secret.Namespace {
			t.Fatalf("role namespace = %q, want %q", role.Namespace, secret.Namespace)
		}
		if len(role.Rules) != 1 {
			t.Fatalf("role rules = %#v, want one secrets rule", role.Rules)
		}
		if !policyRuleEqual(role.Rules[0], wantRule) {
			t.Fatalf("role rule = %#v, want %#v", role.Rules[0], wantRule)
		}

		binding := testRoleBinding(certControllerRoleBindingAssetName)
		if binding.Namespace != secret.Namespace {
			t.Fatalf("rolebinding namespace = %q, want %q", binding.Namespace, secret.Namespace)
		}
		if binding.RoleRef.Kind != "Role" || binding.RoleRef.Name != role.Name {
			t.Fatalf("roleRef = %#v, want Role %s", binding.RoleRef, role.Name)
		}
		sa := testServiceAccount(certControllerServiceAccountAssetName)
		if len(binding.Subjects) != 1 ||
			binding.Subjects[0].Kind != roleBindingSubjectKind ||
			binding.Subjects[0].Name != sa.Name ||
			binding.Subjects[0].Namespace != secret.Namespace {
			t.Fatalf("subjects = %#v, want ServiceAccount %s/%s", binding.Subjects, secret.Namespace, sa.Name)
		}
	})

	t.Run("reconcile creates the role and drops secrets from the clusterrole", func(t *testing.T) {
		t.Parallel()

		r := testReconciler(t)
		mock := &fakes.FakeCtrlClient{}
		r.CtrlClient = mock
		esc := commontest.TestExternalSecretsConfig()
		if err := r.createOrApplyRBACResource(esc, testResourceMetadata(esc), false); err != nil {
			t.Fatalf("createOrApplyRBACResource() unexpected error: %v", err)
		}

		var role *rbacv1.Role
		var binding *rbacv1.RoleBinding
		for i := 0; i < mock.CreateCallCount(); i++ {
			_, obj, _ := mock.CreateArgsForCall(i)
			switch o := obj.(type) {
			case *rbacv1.ClusterRole:
				if o.Name == testClusterRole(certControllerClusterRoleAssetName).Name {
					if rules := secretPolicyRules(o.Rules); len(rules) != 0 {
						t.Errorf("created ClusterRole grants secrets: %#v", rules)
					}
				}
			case *rbacv1.Role:
				if o.Name == testRole(certControllerRoleAssetName).Name {
					role = o
				}
			case *rbacv1.RoleBinding:
				if o.Name == testRoleBinding(certControllerRoleBindingAssetName).Name {
					binding = o
				}
			}
		}
		if role == nil {
			t.Fatal("expected cert-controller webhook Secret Role to be created")
		}
		if role.Namespace != OperandDefaultNamespace || len(role.Rules) != 1 || !policyRuleEqual(role.Rules[0], wantRule) {
			t.Fatalf("created role = %s/%s rules %#v", role.Namespace, role.Name, role.Rules)
		}
		sa := testServiceAccount(certControllerServiceAccountAssetName)
		if binding == nil || binding.RoleRef.Kind != "Role" || binding.RoleRef.Name != role.Name ||
			len(binding.Subjects) != 1 || binding.Subjects[0].Name != sa.Name || binding.Subjects[0].Namespace != OperandDefaultNamespace {
			t.Fatalf("created rolebinding = %#v", binding)
		}
	})

	t.Run("role is skipped when cert-manager is enabled", func(t *testing.T) {
		t.Parallel()

		r := testReconciler(t)
		mock := &fakes.FakeCtrlClient{}
		r.CtrlClient = mock
		esc := commontest.TestExternalSecretsConfig()
		esc.Spec.ControllerConfig.CertProvider = &operatorv1alpha1.CertProvidersConfig{
			CertManager: &operatorv1alpha1.CertManagerConfig{
				Mode: operatorv1alpha1.Enabled,
			},
		}
		if err := r.createOrApplyRBACResource(esc, testResourceMetadata(esc), false); err != nil {
			t.Fatalf("createOrApplyRBACResource() unexpected error: %v", err)
		}

		roleName := testRole(certControllerRoleAssetName).Name
		for i := 0; i < mock.CreateCallCount(); i++ {
			_, obj, _ := mock.CreateArgsForCall(i)
			if role, ok := obj.(*rbacv1.Role); ok && role.Name == roleName {
				t.Fatalf("cert-controller Role %s was created while cert-manager is enabled", roleName)
			}
			if binding, ok := obj.(*rbacv1.RoleBinding); ok && binding.Name == roleName {
				t.Fatalf("cert-controller RoleBinding %s was created while cert-manager is enabled", roleName)
			}
		}
	})
}

func secretPolicyRules(rules []rbacv1.PolicyRule) []rbacv1.PolicyRule {
	var matched []rbacv1.PolicyRule
	for _, rule := range rules {
		if slices.Contains(rule.Resources, "secrets") {
			matched = append(matched, rule)
		}
	}
	return matched
}

func policyRuleEqual(got, want rbacv1.PolicyRule) bool {
	return slices.Equal(got.APIGroups, want.APIGroups) &&
		slices.Equal(got.Resources, want.Resources) &&
		slices.Equal(got.ResourceNames, want.ResourceNames) &&
		slices.Equal(got.Verbs, want.Verbs)
}
