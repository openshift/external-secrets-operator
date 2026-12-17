package external_secrets

import (
	"fmt"
	"os"

	certmanagerapi "github.com/cert-manager/cert-manager/pkg/apis/certmanager"
	certmanagerv1 "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	operatorv1alpha1 "github.com/openshift/external-secrets-operator/api/v1alpha1"
	"github.com/openshift/external-secrets-operator/pkg/controller/common"
)

const (
	// externalsecretsCommonName is the name commonly used for naming resources.
	externalsecretsCommonName = "external-secrets"

	// ControllerName is the name of the controller used in logs and events.
	ControllerName = externalsecretsCommonName + "-controller"

	// OperandDefaultNamespace is the default namespace for the external-secrets operand.
	OperandDefaultNamespace = externalsecretsCommonName

	// OperandCoreControllerDeployment is the core external-secrets controller Deployment name.
	OperandCoreControllerDeployment = externalsecretsCommonName
	// OperandWebhookDeployment is the external-secrets webhook Deployment name.
	OperandWebhookDeployment = externalsecretsCommonName + "-webhook"
	// OperandCertControllerDeployment is the in-tree cert-controller Deployment name.
	OperandCertControllerDeployment = externalsecretsCommonName + "-cert-controller"
	// OperandBitwardenSDKServerDeployment is the bitwarden-sdk-server Deployment name.
	OperandBitwardenSDKServerDeployment = "bitwarden-sdk-server"

	// OperandCoreControllerContainer is the core controller container name.
	OperandCoreControllerContainer = externalsecretsCommonName
	// OperandWebhookContainer is the webhook container name.
	OperandWebhookContainer = "webhook"
	// OperandCertControllerContainer is the cert-controller container name.
	OperandCertControllerContainer = "cert-controller"

	// UnsafeAllowGenericTargetsArg is the core controller argument that enables generic target support.
	UnsafeAllowGenericTargetsArg = "--unsafe-allow-generic-targets=true"

	// LeaderElectionArg is included in the default container args for the core controller
	// and cert-controller so that only one replica actively reconciles at a time. It is
	// kept even at replicas=1 because rolling updates can briefly run two pods.
	// For more details, refer https://github.com/openshift/external-secrets-operator/pull/189#discussion_r4255826454
	LeaderElectionArg = "--enable-leader-election=true"

	// OperandBitwardenContainer is the bitwarden container name.
	OperandBitwardenContainer = "bitwarden-sdk-server"

	// OperandCoreControllerPodPrefix matches the core controller pod name prefix.
	OperandCoreControllerPodPrefix = OperandCoreControllerDeployment + "-"
	// OperandWebhookPodPrefix matches the webhook pod name prefix.
	OperandWebhookPodPrefix = OperandWebhookDeployment + "-"
	// OperandCertControllerPodPrefix matches the cert-controller pod name prefix.
	OperandCertControllerPodPrefix = OperandCertControllerDeployment + "-"

	// ManagedResourceLabelKey identifies operator-managed operand resources.
	// The controller uses this label on secondary watches to map event signals
	// back to the primary ExternalSecretsConfig owner instance.
	ManagedResourceLabelKey = "app"
	// ManagedResourceLabelValue is the label value paired with ManagedResourceLabelKey.
	ManagedResourceLabelValue = "external-secrets"
	// WatchedResourceLabelKey is applied to user-provided resources referenced in
	// ExternalSecretsConfig spec so changes enqueue reconciliation.
	WatchedResourceLabelKey = "externalsecretsconfig.operator.openshift.io/watching"
	// WatchedResourceLabelValue is paired with WatchedResourceLabelKey.
	WatchedResourceLabelValue = "true"

	// TrustedCABundleInjectLabel triggers OpenShift CNO to inject cluster-wide CA certificates.
	TrustedCABundleInjectLabel = "config.openshift.io/inject-trusted-cabundle"

	// ProxyTrustedCABundleConfigMapName is the operator-managed ConfigMap for proxy CA injection.
	ProxyTrustedCABundleConfigMapName = externalsecretsCommonName + "-trusted-ca-bundle"
	// ProxyTrustedCABundleVolumeName is the volume name for the proxy/CNO trusted CA bundle.
	ProxyTrustedCABundleVolumeName = "trusted-ca-bundle"
	// ProxyTrustedCABundleMountPath is where the proxy trusted CA bundle is mounted in containers.
	ProxyTrustedCABundleMountPath = "/etc/pki/tls/certs"

	// UserCABundleVolumeName is the volume name for a user-specified trustedCABundle ConfigMap.
	UserCABundleVolumeName = "user-ca-bundle"
	// UserCABundleMountPath is where the user CA bundle is mounted in the core controller.
	UserCABundleMountPath = "/etc/pki/tls/user-certs"
	// UserCABundleKeyPath is the ConfigMap data key and projected filename for the user CA bundle.
	UserCABundleKeyPath = "ca-bundle.crt"

	// SSLCertDirEnvVar tells Go's TLS library which directories to search for CA certificates.
	SSLCertDirEnvVar = "SSL_CERT_DIR"
	// SSLCertDirValue is set on the core controller when user trustedCABundle is configured.
	SSLCertDirValue = "/etc/pki/tls/user-certs:/etc/pki/tls/certs:/etc/ssl/certs"

	// finalizer name for externalsecretsconfigs.operator.openshift.io resource.
	finalizer = "externalsecretsconfigs.operator.openshift.io/" + ControllerName

	// controllerProcessedAnnotation is the annotation added to external-secrets resource once after
	// successful reconciliation by the controller.
	controllerProcessedAnnotation = "operator.openshift.io/external-secrets-processed"

	// certificateCRDGroupVersion is the group and version of the Certificate CRD provided by cert-manager project.
	certificateCRDGroupVersion = "cert-manager.io/v1"

	// certificateCRDName is the name of the Certificate CRD provided by cert-manager project.
	certificateCRDName = "certificates"

	// externalsecretsImageVersionEnvVarName is the environment variable key name
	// containing the image version of the external-secrets operand as value.
	externalsecretsImageVersionEnvVarName = "OPERAND_EXTERNAL_SECRETS_IMAGE_VERSION"

	// externalsecretsImageEnvVarName is the environment variable key name
	// containing the image name of the external-secrets as value.
	externalsecretsImageEnvVarName = "RELATED_IMAGE_EXTERNAL_SECRETS"

	// bitwardenImageEnvVarName is the environment variable key name
	// containing the image name of the bitwarden-sdk-server as value.
	bitwardenImageEnvVarName = "RELATED_IMAGE_BITWARDEN_SDK_SERVER"

	// bitwardenImageVersionEnvVarName is the environment variable key name
	// containing the image version of the bitwarden-sdk-server as value.
	bitwardenImageVersionEnvVarName = "BITWARDEN_SDK_SERVER_IMAGE_VERSION"

	// TODO: Remove in v1.4.0. Backported to 1.1/1.2 as a temporary escape hatch;
	// v1.3.0 adds ExternalSecretsConfig advancedOverrides for per-component Deployment
	// overrides and is the migration window before these env vars are removed.
	//
	// OperandExternalSecretsArgsEnvVar is the operator env var for core controller container args overrides.
	OperandExternalSecretsArgsEnvVar = "OPERAND_EXTERNAL_SECRETS_ARGS"
	// OperandWebhookArgsEnvVar is the operator env var for webhook container args overrides.
	OperandWebhookArgsEnvVar = "OPERAND_WEBHOOK_ARGS"
	// OperandCertControllerArgsEnvVar is the operator env var for cert-controller container args overrides.
	OperandCertControllerArgsEnvVar = "OPERAND_CERT_CONTROLLER_ARGS"
	// OperandBitwardenSDKServerArgsEnvVar is the operator env var for bitwarden-sdk-server container args overrides.
	OperandBitwardenSDKServerArgsEnvVar = "OPERAND_BITWARDEN_SDK_SERVER_ARGS"

	// RestrictSecretStoreAuthProvidersEnvVar is the Subscription environment variable for
	// --restrict-secretstore-auth-providers. OLM copies Subscription spec.config.env onto the
	// operator Deployment, and the container arg expands this value.
	RestrictSecretStoreAuthProvidersEnvVar = "OPERATOR_RESTRICT_SECRETSTORE_AUTH_PROVIDERS"
	// RestrictSecretStoreAuthProvidersDefault denies admission for every provider.
	RestrictSecretStoreAuthProvidersDefault = "all"
	// RestrictSecretStoreAuthProvidersNone installs every validating admission policy but
	// downgrades all bindings to Audit, so nothing is denied and violations are still recorded.
	RestrictSecretStoreAuthProvidersNone = "none"

	// Secret store auth provider names accepted by --restrict-secretstore-auth-providers.
	secretStoreAuthProviderVault      = "vault"
	secretStoreAuthProviderAkeyless   = "akeyless"
	secretStoreAuthProviderInfisical  = "infisical"
	secretStoreAuthProviderIBM        = "ibm"
	secretStoreAuthProviderGCP        = "gcp"
	secretStoreAuthProviderKubernetes = "kubernetes"
	secretStoreAuthProviderCRD        = "crd"

	// certmanagerTLSSecretWebhook is the TLS secret created by cert-manager for the webhook component. A different
	// name is used to avoiding clash with the secret created by the inbuilt cert-controller component.
	certmanagerTLSSecretWebhook = "external-secrets-webhook-cm"

	// Proxy environment variable names (uppercase).
	httpProxyEnvVar  = "HTTP_PROXY"
	httpsProxyEnvVar = "HTTPS_PROXY"
	noProxyEnvVar    = "NO_PROXY"

	// Proxy environment variable names (lowercase) - required for compatibility with some applications.
	httpProxyEnvVarLowercase  = "http_proxy"
	httpsProxyEnvVarLowercase = "https_proxy"
	noProxyEnvVarLowercase    = "no_proxy"

	// systemNetworkPolicyPrefix is prepended to all operator-managed static network policy names.
	systemNetworkPolicyPrefix = "eso-sys-"

	// userNetworkPolicyPrefix is prepended to user-defined network policy names from the CR spec.
	userNetworkPolicyPrefix = "eso-user-"

	// TODO: Remove after 3 releases(in v1.5.0) once the migration from
	// unprefixed to eso-sys-/eso-user- network policy names is no longer needed.
	//
	// skipNPCleanupAnnotation marks that the one-time migration cleanup of unprefixed
	// network policies has already run, so subsequent reconciles can skip it.
	skipNPCleanupAnnotation = "externalsecretsconfig.operator.openshift.io/skip-np-cleanup-check"

	// proxyEgressPolicyName is the Kubernetes object name for the automatic proxy egress policy.
	proxyEgressPolicyName = systemNetworkPolicyPrefix + "allow-proxy-egress"
)

var (
	// certificateCRDGKV is the group.version/kind of the Certificate CRD.
	certificateCRDGKV = fmt.Sprintf("certificate.%s/%s", certmanagerv1.SchemeGroupVersion.Group, certmanagerv1.SchemeGroupVersion.Version)
)

var (
	// controllerDefaultResourceLabels is the default set of labels added to all resources
	// created for external-secrets deployment.
	controllerDefaultResourceLabels = map[string]string{
		"app":                          externalsecretsCommonName,
		"app.kubernetes.io/version":    os.Getenv(externalsecretsImageVersionEnvVarName),
		"app.kubernetes.io/managed-by": common.ExternalSecretsOperatorCommonName,
		"app.kubernetes.io/part-of":    common.ExternalSecretsOperatorCommonName,
	}

	// operandNamespacePodSecurityLabelSyncKey is OpenShift's per-namespace switch for the
	// PSA label syncer. The operator never sets this key; it only reacts to its value:
	//   - "false": sync is off → operator overwrites PSA labels to restricted
	//   - absent or "true": sync may run → operator only fill-if-absent
	operandNamespacePodSecurityLabelSyncKey = "security.openshift.io/scc.podSecurityLabelSync"

	// operandNamespacePodSecurityLabels are the restricted Pod Security Admission labels
	// applied to the operand Namespace. OpenShift SCC remains the primary enforcement;
	// these labels are defense-in-depth. The operator does not set *-version labels.
	operandNamespacePodSecurityLabels = map[string]string{
		"pod-security.kubernetes.io/enforce": "restricted",
		"pod-security.kubernetes.io/audit":   "restricted",
		"pod-security.kubernetes.io/warn":    "restricted",
	}

	// featureContainerArgs maps ExternalSecretsManager feature names to the container
	// argument appended when that feature is enabled and the deployment declares support
	// via updateOptionalFeatures. Only features listed in both ESM (enabled) and the
	// deployment's supportedFeatures slice are applied.
	featureContainerArgs = map[operatorv1alpha1.FeatureName]string{
		operatorv1alpha1.UnsafeAllowGenericTargets: UnsafeAllowGenericTargetsArg,
	}
)

// asset names are the files present in the root `bindata/` dir, which are then loaded to
// and made available by the pkg/operator/assets package.
const (
	externalsecretsNamespaceAssetName               = "operands/external-secrets/namespace_external-secrets.yml"
	bitwardenCertificateAssetName                   = "operands/external-secrets/certificate_bitwarden-tls-certs.yml"
	webhookCertificateAssetName                     = "operands/external-secrets/certificate_external-secrets-webhook.yml"
	certControllerClusterRoleAssetName              = "operands/external-secrets/clusterrole_external-secrets-cert-controller.yml"
	controllerClusterRoleAssetName                  = "operands/external-secrets/clusterrole_external-secrets-controller.yml"
	controllerClusterRoleEditAssetName              = "operands/external-secrets/clusterrole_external-secrets-edit.yml"
	controllerClusterRoleServiceBindingsAssetName   = "operands/external-secrets/clusterrole_external-secrets-servicebindings.yml"
	controllerClusterRoleViewAssetName              = "operands/external-secrets/clusterrole_external-secrets-view.yml"
	certControllerClusterRoleBindingAssetName       = "operands/external-secrets/clusterrolebinding_external-secrets-cert-controller.yml"
	controllerClusterRoleBindingAssetName           = "operands/external-secrets/clusterrolebinding_external-secrets-controller.yml"
	bitwardenDeploymentAssetName                    = "operands/external-secrets/deployment_bitwarden-sdk-server.yml"
	controllerDeploymentAssetName                   = "operands/external-secrets/deployment_external-secrets.yml"
	certControllerDeploymentAssetName               = "operands/external-secrets/deployment_external-secrets-cert-controller.yml"
	webhookDeploymentAssetName                      = "operands/external-secrets/deployment_external-secrets-webhook.yml"
	controllerRoleLeaderElectionAssetName           = "operands/external-secrets/role_external-secrets-leaderelection.yml"
	controllerRoleBindingLeaderElectionAssetName    = "operands/external-secrets/rolebinding_external-secrets-leaderelection.yml"
	webhookTLSSecretAssetName                       = "operands/external-secrets/secret_external-secrets-webhook.yml"
	bitwardenServiceAssetName                       = "operands/external-secrets/service_bitwarden-sdk-server.yml"
	webhookServiceAssetName                         = "operands/external-secrets/service_external-secrets-webhook.yml"
	metricsServiceAssetName                         = "operands/external-secrets/service_external-secrets-metrics.yml"
	certControllerMetricsServiceAssetName           = "operands/external-secrets/service_external-secrets-cert-controller-metrics.yml"
	controllerServiceAccountAssetName               = "operands/external-secrets/serviceaccount_external-secrets.yml"
	bitwardenServiceAccountAssetName                = "operands/external-secrets/serviceaccount_bitwarden-sdk-server.yml"
	certControllerServiceAccountAssetName           = "operands/external-secrets/serviceaccount_external-secrets-cert-controller.yml"
	webhookServiceAccountAssetName                  = "operands/external-secrets/serviceaccount_external-secrets-webhook.yml"
	validatingWebhookExternalSecretCRDAssetName     = "operands/external-secrets/validatingwebhookconfiguration_externalsecret-validate.yml"
	validatingWebhookSecretStoreCRDAssetName        = "operands/external-secrets/validatingwebhookconfiguration_secretstore-validate.yml"
	denyAllNetworkPolicyAssetName                   = "operator/networkpolicies/deny-all.yml"
	allowMainControllerTrafficAssetName             = "operator/networkpolicies/allow-api-server-egress-for-main-controller-traffic.yml"
	allowWebhookTrafficAssetName                    = "operator/networkpolicies/allow-api-server-egress-for-webhook-traffic.yml"
	allowCertControllerTrafficAssetName             = "operator/networkpolicies/allow-api-server-egress-for-cert-controller-traffic.yml"
	allowBitwardenServerTrafficAssetName            = "operator/networkpolicies/allow-api-server-egress-for-bitwarden-sever.yml"
	allowDNSTrafficAssetName                        = "operator/networkpolicies/allow-dns.yml"
	vaultRequireExplicitK8sAuthPolicyAssetName      = "operator/validatingadmissionpolicies/eso-vault-require-explicit-k8s-auth.yml"
	vaultRequireExplicitK8sAuthBindingAssetName     = "operator/validatingadmissionpolicies/eso-vault-require-explicit-k8s-auth-binding.yml"
	akeylessRequireExplicitK8sAuthPolicyAssetName   = "operator/validatingadmissionpolicies/eso-akeyless-require-explicit-k8s-auth.yml"
	akeylessRequireExplicitK8sAuthBindingAssetName  = "operator/validatingadmissionpolicies/eso-akeyless-require-explicit-k8s-auth-binding.yml"
	infisicalDenyNamespacedK8sAuthPolicyAssetName   = "operator/validatingadmissionpolicies/eso-infisical-deny-namespaced-k8s-auth.yml"
	infisicalDenyNamespacedK8sAuthBindingAssetName  = "operator/validatingadmissionpolicies/eso-infisical-deny-namespaced-k8s-auth-binding.yml"
	ibmDenyNamespacedContainerAuthPolicyAssetName   = "operator/validatingadmissionpolicies/eso-ibm-deny-namespaced-container-auth.yml"
	ibmDenyNamespacedContainerAuthBindingAssetName  = "operator/validatingadmissionpolicies/eso-ibm-deny-namespaced-container-auth-binding.yml"
	gcpDenyNamespacedWIFCredConfigPolicyAssetName   = "operator/validatingadmissionpolicies/eso-gcp-deny-namespaced-wif-credconfig.yml"
	gcpDenyNamespacedWIFCredConfigBindingAssetName  = "operator/validatingadmissionpolicies/eso-gcp-deny-namespaced-wif-credconfig-binding.yml"
	kubernetesDenyNamespacedAuthRefPolicyAssetName  = "operator/validatingadmissionpolicies/eso-kubernetes-deny-namespaced-authref.yml"
	kubernetesDenyNamespacedAuthRefBindingAssetName = "operator/validatingadmissionpolicies/eso-kubernetes-deny-namespaced-authref-binding.yml"
	crdDenyNamespacedAuthRefPolicyAssetName         = "operator/validatingadmissionpolicies/eso-crd-deny-namespaced-authref.yml"
	crdDenyNamespacedAuthRefBindingAssetName        = "operator/validatingadmissionpolicies/eso-crd-deny-namespaced-authref-binding.yml"
)

var (
	clusterIssuerKind = certmanagerv1.ClusterIssuerKind
	issuerKind        = certmanagerv1.IssuerKind
	issuerGroup       = certmanagerapi.GroupName

	// certificatePrivateKey is the operator-enforced key material for cert-manager
	// Certificate resources (ECDSA P-256 / PKCS8). Applied in updateCertificateParams
	// so helm-refreshed bindata cannot regress to cert-manager's RSA default.
	certificatePrivateKey = certmanagerv1.CertificatePrivateKey{
		RotationPolicy: certmanagerv1.RotationPolicyAlways,
		Algorithm:      certmanagerv1.ECDSAKeyAlgorithm,
		Encoding:       certmanagerv1.PKCS8,
		Size:           256,
	}
)
