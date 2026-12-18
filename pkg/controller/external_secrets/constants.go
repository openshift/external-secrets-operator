package external_secrets

import (
	"fmt"
	"os"

	certmanagerapi "github.com/cert-manager/cert-manager/pkg/apis/certmanager"
	certmanagerv1 "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	"github.com/openshift/external-secrets-operator/pkg/controller/common"
)

const (
	// externalsecretsCommonName is the name commonly used for naming resources.
	externalsecretsCommonName = "external-secrets"

	// ControllerName is the name of the controller used in logs and events.
	ControllerName = externalsecretsCommonName + "-controller"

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

	// externalsecretsDefaultNamespace is the namespace where the `external-secrets` operand required resources
	// will be created, when ExternalSecretsConfig.Spec.Namespace is not set.
	externalsecretsDefaultNamespace = "external-secrets"

	// certmanagerTLSSecretWebhook is the TLS secret created by cert-manager for the webhook component. A different
	// name is used to avoiding clash with the secret created by the inbuilt cert-controller component.
	certmanagerTLSSecretWebhook = "external-secrets-webhook-cm"
	// trustedCABundleConfigMapName is the name of the ConfigMap containing the trusted CA bundle.
	trustedCABundleConfigMapName = externalsecretsCommonName + "-trusted-ca-bundle"

	// trustedCABundleInjectLabel is the label that triggers OpenShift CNO to inject cluster-wide CA certificates.
	trustedCABundleInjectLabel = "config.openshift.io/inject-trusted-cabundle"

	// trustedCABundleVolumeName is the name of the volume for mounting the CA bundle.
	trustedCABundleVolumeName = "trusted-ca-bundle"

	// trustedCABundleMountPath is the path where the CA bundle should be mounted in containers
	// Default certificate path is taken from the golang source:
	// https://cs.opensource.google/go/go/+/refs/tags/go1.24.4:src/crypto/x509/root_linux.go;l=22
	trustedCABundleMountPath = "/etc/pki/tls/certs"

	// Proxy environment variable names (uppercase).
	httpProxyEnvVar  = "HTTP_PROXY"
	httpsProxyEnvVar = "HTTPS_PROXY"
	noProxyEnvVar    = "NO_PROXY"

	// Proxy environment variable names (lowercase) - required for compatibility with some applications.
	httpProxyEnvVarLowercase  = "http_proxy"
	httpsProxyEnvVarLowercase = "https_proxy"
	noProxyEnvVarLowercase    = "no_proxy"

	// specific containers when applying OverrideEnv configurations.
	controllerContainerName     = "external-secrets"
	webhookContainerName        = "webhook"
	certControllerContainerName = "cert-controller"
	bitwardenContainerName      = "bitwarden-sdk-server"

	// Operand deployment / container names used by e2e and env-based arg overrides.
	OperandCoreControllerDeployment     = externalsecretsCommonName
	OperandWebhookDeployment            = externalsecretsCommonName + "-webhook"
	OperandCertControllerDeployment     = externalsecretsCommonName + "-cert-controller"
	OperandBitwardenSDKServerDeployment = "bitwarden-sdk-server"

	OperandCoreControllerContainer = controllerContainerName
	OperandWebhookContainer        = webhookContainerName
	OperandCertControllerContainer = certControllerContainerName
	OperandBitwardenContainer      = bitwardenContainerName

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
)

// asset names are the files present in the root `bindata/` dir, which are then loaded to
// and made available by the pkg/operator/assets package.
const (
	externalsecretsNamespaceAssetName               = "external-secrets/external-secrets-namespace.yaml"
	bitwardenCertificateAssetName                   = "external-secrets/certificate_bitwarden-tls-certs.yml"
	webhookCertificateAssetName                     = "external-secrets/resources/certificate_external-secrets-webhook.yml"
	certControllerClusterRoleAssetName              = "external-secrets/resources/clusterrole_external-secrets-cert-controller.yml"
	controllerClusterRoleAssetName                  = "external-secrets/resources/clusterrole_external-secrets-controller.yml"
	controllerClusterRoleEditAssetName              = "external-secrets/resources/clusterrole_external-secrets-edit.yml"
	controllerClusterRoleServiceBindingsAssetName   = "external-secrets/resources/clusterrole_external-secrets-servicebindings.yml"
	controllerClusterRoleViewAssetName              = "external-secrets/resources/clusterrole_external-secrets-view.yml"
	certControllerClusterRoleBindingAssetName       = "external-secrets/resources/clusterrolebinding_external-secrets-cert-controller.yml"
	controllerClusterRoleBindingAssetName           = "external-secrets/resources/clusterrolebinding_external-secrets-controller.yml"
	bitwardenDeploymentAssetName                    = "external-secrets/resources/deployment_bitwarden-sdk-server.yml"
	controllerDeploymentAssetName                   = "external-secrets/resources/deployment_external-secrets.yml"
	certControllerDeploymentAssetName               = "external-secrets/resources/deployment_external-secrets-cert-controller.yml"
	webhookDeploymentAssetName                      = "external-secrets/resources/deployment_external-secrets-webhook.yml"
	controllerRoleLeaderElectionAssetName           = "external-secrets/resources/role_external-secrets-leaderelection.yml"
	controllerRoleBindingLeaderElectionAssetName    = "external-secrets/resources/rolebinding_external-secrets-leaderelection.yml"
	webhookTLSSecretAssetName                       = "external-secrets/resources/secret_external-secrets-webhook.yml"
	bitwardenServiceAssetName                       = "external-secrets/resources/service_bitwarden-sdk-server.yml"
	webhookServiceAssetName                         = "external-secrets/resources/service_external-secrets-webhook.yml"
	metricsServiceAssetName                         = "external-secrets/resources/service_external-secrets-metrics.yml"
	certControllerMetricsServiceAssetName           = "external-secrets/resources/service_external-secrets-cert-controller-metrics.yml"
	controllerServiceAccountAssetName               = "external-secrets/resources/serviceaccount_external-secrets.yml"
	bitwardenServiceAccountAssetName                = "external-secrets/resources/serviceaccount_bitwarden-sdk-server.yml"
	certControllerServiceAccountAssetName           = "external-secrets/resources/serviceaccount_external-secrets-cert-controller.yml"
	webhookServiceAccountAssetName                  = "external-secrets/resources/serviceaccount_external-secrets-webhook.yml"
	validatingWebhookExternalSecretCRDAssetName     = "external-secrets/resources/validatingwebhookconfiguration_externalsecret-validate.yml"
	validatingWebhookSecretStoreCRDAssetName        = "external-secrets/resources/validatingwebhookconfiguration_secretstore-validate.yml"
	denyAllNetworkPolicyAssetName                   = "external-secrets/networkpolicy_deny-all.yaml"
	allowMainControllerTrafficAssetName             = "external-secrets/networkpolicy_allow-api-server-egress-for-main-controller-traffic.yaml"
	allowWebhookTrafficAssetName                    = "external-secrets/networkpolicy_allow-api-server-and-webhook-traffic.yaml"
	allowCertControllerTrafficAssetName             = "external-secrets/networkpolicy_allow-api-server-egress-for-cert-controller-traffic.yaml"
	allowBitwardenServerTrafficAssetName            = "external-secrets/networkpolicy_allow-api-server-egress-for-bitwarden-sever.yaml"
	allowDnsTrafficAsserName                        = "external-secrets/networkpolicy_allow-dns.yaml"
	vaultRequireExplicitK8sAuthPolicyAssetName      = "external-secrets/validatingadmissionpolicies/eso-vault-require-explicit-k8s-auth.yml"
	vaultRequireExplicitK8sAuthBindingAssetName     = "external-secrets/validatingadmissionpolicies/eso-vault-require-explicit-k8s-auth-binding.yml"
	akeylessRequireExplicitK8sAuthPolicyAssetName   = "external-secrets/validatingadmissionpolicies/eso-akeyless-require-explicit-k8s-auth.yml"
	akeylessRequireExplicitK8sAuthBindingAssetName  = "external-secrets/validatingadmissionpolicies/eso-akeyless-require-explicit-k8s-auth-binding.yml"
	infisicalDenyNamespacedK8sAuthPolicyAssetName   = "external-secrets/validatingadmissionpolicies/eso-infisical-deny-namespaced-k8s-auth.yml"
	infisicalDenyNamespacedK8sAuthBindingAssetName  = "external-secrets/validatingadmissionpolicies/eso-infisical-deny-namespaced-k8s-auth-binding.yml"
	ibmDenyNamespacedContainerAuthPolicyAssetName   = "external-secrets/validatingadmissionpolicies/eso-ibm-deny-namespaced-container-auth.yml"
	ibmDenyNamespacedContainerAuthBindingAssetName  = "external-secrets/validatingadmissionpolicies/eso-ibm-deny-namespaced-container-auth-binding.yml"
	gcpDenyNamespacedWIFCredConfigPolicyAssetName   = "external-secrets/validatingadmissionpolicies/eso-gcp-deny-namespaced-wif-credconfig.yml"
	gcpDenyNamespacedWIFCredConfigBindingAssetName  = "external-secrets/validatingadmissionpolicies/eso-gcp-deny-namespaced-wif-credconfig-binding.yml"
	kubernetesDenyNamespacedAuthRefPolicyAssetName  = "external-secrets/validatingadmissionpolicies/eso-kubernetes-deny-namespaced-authref.yml"
	kubernetesDenyNamespacedAuthRefBindingAssetName = "external-secrets/validatingadmissionpolicies/eso-kubernetes-deny-namespaced-authref-binding.yml"
)

var (
	clusterIssuerKind = certmanagerv1.ClusterIssuerKind
	issuerKind        = certmanagerv1.IssuerKind
	issuerGroup       = certmanagerapi.GroupName
)
