/*
Copyright 2025.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	crdv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2/textlogger"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/metrics/filters"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	certmanagerv1 "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	configv1 "github.com/openshift/api/config/v1"
	openshifttls "github.com/openshift/controller-runtime-common/pkg/tls"
	libgocrypto "github.com/openshift/library-go/pkg/crypto"

	operatorv1alpha1 "github.com/openshift/external-secrets-operator/api/v1alpha1"
	escontroller "github.com/openshift/external-secrets-operator/pkg/controller/external_secrets"
	"github.com/openshift/external-secrets-operator/pkg/operator"
	"github.com/openshift/external-secrets-operator/pkg/tlsprofile"
	"github.com/openshift/external-secrets-operator/pkg/version"
	// +kubebuilder:scaffold:imports
)

const (
	// metricsCertFileName is the certificate filename, which should be present
	// at the passed `metrics-cert-dir` path.
	metricsCertFileName = "tls.crt"

	// metricsKeyFileName is the private key filename, which should be present
	// at the passed `metrics-cert-dir` path.
	metricsKeyFileName = "tls.key"

	openshiftCACertificateFile = "/var/run/secrets/kubernetes.io/serviceaccount/service-ca.crt"

	// startupTLSProfileTimeout defines the max waiting timeout for reading cluster TLS profile at startup.
	startupTLSProfileTimeout = 30 * time.Second
)

// validateMetricsCertDir validates that the certificate and key files exist in the given directory.
// Returns an error if validation fails.
func validateMetricsCertDir(certDir string) error {
	if _, err := os.Stat(filepath.Join(certDir, metricsCertFileName)); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(certDir, metricsKeyFileName)); err != nil {
		return err
	}
	return nil
}

// loadOpenShiftCACertPool loads the OpenShift service CA certificate and returns a cert pool.
// Falls back to system cert pool if available, otherwise creates a new empty pool.
func loadOpenShiftCACertPool() (*x509.CertPool, error) {
	certPool, err := x509.SystemCertPool()
	if err != nil {
		certPool = x509.NewCertPool()
	}

	openshiftCACert, err := os.ReadFile(openshiftCACertificateFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read OpenShift service CA certificate file %q: %w", openshiftCACertificateFile, err)
	}

	if ok := certPool.AppendCertsFromPEM(openshiftCACert); !ok {
		return nil, fmt.Errorf("failed to parse any certificate from OpenShift service CA certificate file %q", openshiftCACertificateFile)
	}
	return certPool, nil
}

var (
	scheme   = runtime.NewScheme()
	setupLog = ctrl.Log.WithName("setup")
)

// disableHTTP2 disables HTTP/2 on a TLS listener, since HTTP/2 is prone to
// known vulnerabilities (e.g. Rapid Reset) that are not worth the risk for the
// operator's own serving endpoints.
func disableHTTP2(c *tls.Config) {
	setupLog.Info("disabling http/2 for the metrics server")
	c.NextProtos = []string{"http/1.1"}
}

// configureMetricsServerOptions assembles the metrics server options, wiring up
// secure serving, the OpenShift service CA for client verification, optional
// HTTP/2 disabling, and the cluster TLS profile. All TLS options are collected
// before TLSOpts is assigned so that every option (including the cluster TLS
// profile) is actually honored by the metrics server. A nil tlsProfileSpec
// means no cluster TLS profile is enforced.
func configureMetricsServerOptions(secureMetrics, enableHTTP2 bool, metricsAddr, metricsCerts string) (metricsserver.Options, error) {
	// Metrics endpoint is enabled in 'config/default/kustomization.yaml'. The Metrics options configure the server.
	// More info:
	// - https://pkg.go.dev/sigs.k8s.io/controller-runtime/pkg/metrics/server
	// - https://book.kubebuilder.io/reference/metrics.html
	opts := metricsserver.Options{
		BindAddress: metricsAddr,

		// FilterProvider is used to protect the metrics endpoint with authn/authz.
		// These configurations ensure that only authorized users and service accounts
		// can access the metrics endpoint. The RBAC are configured in 'config/rbac/kustomization.yaml'. More info:
		// https://pkg.go.dev/sigs.k8s.io/controller-runtime/pkg/metrics/filters#WithAuthenticationAndAuthorization
		FilterProvider: filters.WithAuthenticationAndAuthorization,
	}

	var tlsOpts []func(*tls.Config)
	if !enableHTTP2 {
		// if the enable-http2 flag is false (the default), http/2 should be disabled
		// due to its vulnerabilities.
		tlsOpts = append(tlsOpts, disableHTTP2)
	}

	if secureMetrics {
		setupLog.Info("setting up secure metrics server")
		opts.SecureServing = secureMetrics

		if metricsCerts != "" {
			if err := validateMetricsCertDir(metricsCerts); err != nil {
				return opts, fmt.Errorf("metrics certificate validation failed: %w", err)
			}
			setupLog.Info("using certificate key pair found in the configured dir for metrics server")
			opts.CertDir = metricsCerts
			opts.CertName = metricsCertFileName
			opts.KeyName = metricsKeyFileName
		}

		certPool, err := loadOpenShiftCACertPool()
		if err != nil {
			return opts, fmt.Errorf("failed to load OpenShift CA certificate: %w", err)
		}
		setupLog.Info("using openshift service CA for metrics client verification")
		tlsOpts = append(tlsOpts, func(c *tls.Config) {
			c.ClientCAs = certPool
		})

		// nil when no cluster TLS profile is enforced (see
		// libgocrypto.ShouldHonorClusterTLSProfile) - operator defaults apply.
		if tlsCfg := tlsprofile.ServerTLSConfig(nil); tlsCfg != nil {
			tlsOpts = append(tlsOpts, func(c *tls.Config) {
				c.MinVersion = tlsCfg.MinVersion
				c.CipherSuites = tlsCfg.CipherSuites
				c.CurvePreferences = tlsCfg.CurvePreferences
			})
		}
	}

	opts.TLSOpts = tlsOpts
	return opts, nil
}

// startupConfig holds everything read from apiserver.config.openshift.io/cluster
// at operator startup. tlsProfileSpec is the raw resolved profile; whether it
// should be enforced is decided separately via tlsAdherence (see
// libgocrypto.ShouldHonorClusterTLSProfile).
type startupConfig struct {
	tlsProfileSpec configv1.TLSProfileSpec
	tlsAdherence   configv1.TLSAdherencePolicy
	tlsProfileType configv1.TLSProfileType
}

// resolveStartupTLSProfile reads apiserver.config.openshift.io/cluster once at
// startup, using an uncached client because the manager cache is not started yet.
func resolveStartupTLSProfile(ctx context.Context, restConfig *rest.Config, cfg *startupConfig) error {
	uncachedClient, err := client.New(restConfig, client.Options{Scheme: scheme})
	if err != nil {
		return fmt.Errorf("failed to create uncached client for TLS profile resolution: %w", err)
	}
	startupCtx, cancel := context.WithTimeout(ctx, startupTLSProfileTimeout)
	defer cancel()

	fetch := tlsprofile.NewClientReaderAPIServerFetch(tlsprofile.NewClientReaderObjectGetter(uncachedClient))
	apiServer, err := fetch(startupCtx)
	if err != nil {
		if apierrors.IsNotFound(err) {
			setupLog.Info("apiserver.config.openshift.io/cluster not found, skipping cluster TLS profile")
			return nil
		}
		return fmt.Errorf("failed to get apiserver.config.openshift.io/cluster: %w", err)
	}

	tlsProfileSpec, err := openshifttls.GetTLSProfileSpec(apiServer.Spec.TLSSecurityProfile)
	if err != nil {
		return fmt.Errorf("failed to resolve cluster TLS profile: %w", err)
	}

	cfg.tlsProfileSpec = tlsProfileSpec
	cfg.tlsProfileType = resolveTLSProfileType(apiServer.Spec.TLSSecurityProfile)
	cfg.tlsAdherence = apiServer.Spec.TLSAdherence
	return nil
}

// resolveTLSProfileType returns profile.Type, or libgocrypto.DefaultTLSProfileType if profile is
// nil or has no type set. TLSSecurityProfile is optional on apiserver.config.openshift.io/cluster
// and commonly unset; this mirrors GetTLSProfileSpec's own profile == nil || profile.Type == ""
// fallback above so tlsProfileType stays consistent with the resolved tlsProfileSpec instead of
// panicking on a nil pointer.
func resolveTLSProfileType(profile *configv1.TLSSecurityProfile) configv1.TLSProfileType {
	if profile != nil && profile.Type != "" {
		return profile.Type
	}
	return libgocrypto.DefaultTLSProfileType
}

func init() {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(appsv1.AddToScheme(scheme))
	utilruntime.Must(corev1.AddToScheme(scheme))
	utilruntime.Must(networkingv1.AddToScheme(scheme))
	utilruntime.Must(rbacv1.AddToScheme(scheme))
	utilruntime.Must(certmanagerv1.AddToScheme(scheme))
	utilruntime.Must(crdv1.AddToScheme(scheme))
	utilruntime.Must(configv1.Install(scheme))

	utilruntime.Must(operatorv1alpha1.AddToScheme(scheme))
	// +kubebuilder:scaffold:scheme
}

func setStartupConfig(ctx context.Context, restConfig *rest.Config) (*startupConfig, error) {
	startupCfg := new(startupConfig)
	err := resolveStartupTLSProfile(ctx, restConfig, startupCfg)
	if err != nil {
		return nil, err
	}
	return startupCfg, nil
}

func main() {
	var (
		enableLeaderElection             bool
		probeAddr                        string
		logLevel                         int
		enableHTTP2                      bool
		secureMetrics                    bool
		metricsAddr                      string
		metricsCerts                     string
		restrictSecretStoreAuthProviders string
	)

	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8443", "The address the metrics endpoint binds to. "+
		"Use :8443 for HTTPS or :8080 for HTTP. Set to 0 to disable the metrics service.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8081", "The address the probe endpoint binds to.")
	flag.BoolVar(&enableLeaderElection, "leader-elect", false,
		"Enable leader election for controller manager. "+
			"Enabling this will ensure there is only one active controller manager.")
	flag.BoolVar(&secureMetrics, "metrics-secure", true,
		"If set, the metrics endpoint is served securely via HTTPS. Use --metrics-secure=false to use HTTP instead.")
	flag.BoolVar(&enableHTTP2, "enable-http2", false,
		"If set, HTTP/2 will be enabled for the metrics server")
	flag.IntVar(&logLevel, "v", 1, "operator log verbosity")
	flag.StringVar(&metricsCerts, "metrics-cert-dir", "",
		"Secret name containing the certificates for the metrics server which should be present in operator namespace. "+
			"If not provided self-signed certificates will be used")
	flag.StringVar(&restrictSecretStoreAuthProviders, "restrict-secretstore-auth-providers", escontroller.RestrictSecretStoreAuthProvidersDefault,
		"SecretStore auth providers whose validating admission policies deny admission. "+
			"Accepts all, none, or a comma-separated list such as vault,gcp,ibm. "+
			"Valid providers are vault, akeyless, infisical, ibm, gcp, kubernetes, and crd. "+
			"Every provider's policy is always installed; one that is not selected is "+
			"downgraded to Audit rather than removed, so violations are still recorded. "+
			"Unrecognised entries are ignored and fall back to all. "+
			"Set with "+escontroller.RestrictSecretStoreAuthProvidersEnvVar+".")
	flag.Parse()

	logConfig := textlogger.NewConfig(textlogger.Verbosity(logLevel))
	ctrl.SetLogger(textlogger.NewLogger(logConfig))

	setupLog.Info("starting external-secrets-operator", "version", version.String())

	setupLog.Info("secret store auth provider admission policies",
		"restrict-secretstore-auth-providers", restrictSecretStoreAuthProviders)
	secretStoreAuthProviders := escontroller.ParseRestrictSecretStoreAuthProviders(restrictSecretStoreAuthProviders, setupLog)

	// Create the cache builder with CRD checks
	restConfig := ctrl.GetConfigOrDie()

	// Derive a cancellable context from the signal handler so the TLS security
	// profile watcher can trigger a graceful shutdown; the pod is then restarted
	// and picks up the new cluster TLS profile.
	ctx, cancel := context.WithCancel(ctrl.SetupSignalHandler())
	defer cancel()

	// Read the cluster TLS profile once, here. Controllers reuse the recorded spec
	// instead of re-reading the APIServer object, since any change to it restarts
	// the operator.
	startupCfg, err := setStartupConfig(ctx, restConfig)
	if err != nil {
		setupLog.Error(err, "failed to set startup configuration")
		os.Exit(1)
	}

	// startupCfg.tlsProfileSpec is resolved unconditionally; whether it should
	// be enforced is decided separately by ShouldHonorClusterTLSProfile.
	var tlsSpec *configv1.TLSProfileSpec
	if libgocrypto.ShouldHonorClusterTLSProfile(startupCfg.tlsAdherence) {
		tlsSpec = &startupCfg.tlsProfileSpec
		setupLog.Info("cluster TLS profile will be used for both operator and operands",
			"profileType", startupCfg.tlsProfileType)
	} else {
		setupLog.Info("cluster TLS adherence policy does not require honoring the TLS profile; operator and operand defaults apply",
			"tlsAdherence", startupCfg.tlsAdherence)
	}
	if err := tlsprofile.SetTLSConfig(tlsSpec); err != nil {
		setupLog.Error(err, "failed to set TLS configuration")
		os.Exit(1)
	}

	metricsServerOptions, err := configureMetricsServerOptions(secureMetrics, enableHTTP2, metricsAddr, metricsCerts)
	if err != nil {
		setupLog.Error(err, "failed to configure metrics server")
		os.Exit(1)
	}

	cacheBuilder := escontroller.NewCacheBuilder(restConfig)

	mgr, err := ctrl.NewManager(restConfig, ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsServerOptions,
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         enableLeaderElection,
		LeaderElectionID:       "de6a4747.externalsecretsoperator.operator.openshift.io",
		Logger:                 ctrl.Log.WithName("operator-manager"),
		// Configure manager's cache with custom label selectors
		// This replaces the need for a separate custom cache
		NewCache: cacheBuilder,
	})
	if err != nil {
		setupLog.Error(err, "failed to create controller manager")
		os.Exit(1)
	}

	// Watch the cluster APIServer and shut down when the TLS security profile or
	// the adherence policy changes, so the restarted operator re-resolves both its
	// own serving TLS settings and the operand's.
	if err := (&openshifttls.SecurityProfileWatcher{
		Client:                    mgr.GetClient(),
		InitialTLSProfileSpec:     startupCfg.tlsProfileSpec,
		InitialTLSAdherencePolicy: startupCfg.tlsAdherence,
		OnProfileChange: func(_ context.Context, oldSpec, newSpec configv1.TLSProfileSpec) {
			setupLog.Info("cluster TLS security profile changed, shutting down to reload it",
				"oldProfile", oldSpec, "newProfile", newSpec)
			cancel()
		},
		OnAdherencePolicyChange: func(_ context.Context, oldPolicy, newPolicy configv1.TLSAdherencePolicy) {
			setupLog.Info("cluster TLS adherence policy changed, shutting down to reload it",
				"oldPolicy", oldPolicy, "newPolicy", newPolicy)
			cancel()
		},
	}).SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "failed to set up TLS security profile watcher")
		os.Exit(1)
	}

	if err := operator.StartControllers(ctx, mgr, secretStoreAuthProviders); err != nil {
		setupLog.Error(err, "failed to start controllers")
		os.Exit(1)
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "failed to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "failed to set up ready check")
		os.Exit(1)
	}

	setupLog.Info("starting the controller manager")
	if err := mgr.Start(ctx); err != nil {
		setupLog.Error(err, "failed to start controller manager")
		os.Exit(1)
	}
}
