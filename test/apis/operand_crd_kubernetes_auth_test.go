package apis

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// These specs guard the downstream CEL hardening applied to the upstream operand
// CRDs by hack/patch-operand-crd-kubernetes-auth.sh (CVE-2026-133354). Without a
// token source, the external-secrets controller falls back to its own
// ServiceAccount token and sends it to the tenant-supplied provider address, so
// the API server must reject such a resource outright.
//
// Only the namespaced kinds are covered: the cluster-scoped ClusterSecretStore
// is not reachable by a namespace-scoped tenant, so it carries no such rule.
//
// The patch is re-applied on every operand bump; these specs fail loudly if it
// ever gets dropped.
var _ = Describe("Operand CRD kubernetes auth validation", func() {
	const expectedError = "must set serviceAccountRef or secretRef"

	vaultSecretStore := func(name string, kubernetesAuth map[string]any) *unstructured.Unstructured {
		obj := &unstructured.Unstructured{}
		obj.SetAPIVersion("external-secrets.io/v1")
		obj.SetKind("SecretStore")
		obj.SetName(name)
		obj.SetNamespace("default")
		obj.Object["spec"] = map[string]any{
			"provider": map[string]any{
				"vault": map[string]any{
					"server": "https://vault.example.com:8200",
					"path":   "secret",
					"auth": map[string]any{
						"kubernetes": kubernetesAuth,
					},
				},
			},
		}
		return obj
	}

	It("rejects a Vault SecretStore with neither serviceAccountRef nor secretRef", func() {
		err := k8sClient.Create(ctx, vaultSecretStore("vault-no-token-source", map[string]any{
			"mountPath": "kubernetes",
			"role":      "test",
		}))
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring(expectedError))
	})

	It("admits a Vault SecretStore with secretRef", func() {
		obj := vaultSecretStore("vault-secret-ref", map[string]any{
			"mountPath": "kubernetes",
			"role":      "test",
			"secretRef": map[string]any{"name": "vault-token", "key": "token"},
		})
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		Expect(k8sClient.Delete(ctx, obj)).To(Succeed())
	})

	It("admits a Vault SecretStore with serviceAccountRef", func() {
		obj := vaultSecretStore("vault-service-account-ref", map[string]any{
			"mountPath":         "kubernetes",
			"role":              "test",
			"serviceAccountRef": map[string]any{"name": "tenant-sa"},
		})
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		Expect(k8sClient.Delete(ctx, obj)).To(Succeed())
	})

	It("rejects an Akeyless SecretStore with neither serviceAccountRef nor secretRef", func() {
		obj := &unstructured.Unstructured{}
		obj.SetAPIVersion("external-secrets.io/v1")
		obj.SetKind("SecretStore")
		obj.SetName("akeyless-no-token-source")
		obj.SetNamespace("default")
		obj.Object["spec"] = map[string]any{
			"provider": map[string]any{
				"akeyless": map[string]any{
					"akeylessGWApiURL": "https://api.akeyless.example",
					"authSecretRef": map[string]any{
						"kubernetesAuth": map[string]any{
							"accessID":    "test",
							"k8sConfName": "conf",
						},
					},
				},
			},
		}
		err := k8sClient.Create(ctx, obj)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring(expectedError))
	})

	It("rejects a VaultDynamicSecret generator with neither serviceAccountRef nor secretRef", func() {
		obj := &unstructured.Unstructured{}
		obj.SetAPIVersion("generators.external-secrets.io/v1alpha1")
		obj.SetKind("VaultDynamicSecret")
		obj.SetName("vault-dynamic-secret-no-token-source")
		obj.SetNamespace("default")
		obj.Object["spec"] = map[string]any{
			"path":   "creds/role",
			"method": "GET",
			"provider": map[string]any{
				"server": "https://vault.example.com:8200",
				"path":   "secret",
				"auth": map[string]any{
					"kubernetes": map[string]any{"mountPath": "kubernetes", "role": "test"},
				},
			},
		}
		err := k8sClient.Create(ctx, obj)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring(expectedError))
	})
})
