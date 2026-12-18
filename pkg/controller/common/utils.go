package common

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"sync"
	"sync/atomic"

	webhook "k8s.io/api/admissionregistration/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	crdv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	certmanagerv1 "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"

	operatorv1alpha1 "github.com/openshift/external-secrets-operator/api/v1alpha1"
	operatorclient "github.com/openshift/external-secrets-operator/pkg/controller/client"
)

var (
	scheme = runtime.NewScheme()
	codecs = serializer.NewCodecFactory(scheme)
)

// Now is a rip-off of golang's sync.Once functionality but extended to
// support reset.
type Now struct {
	sync.Mutex

	done atomic.Uint32
}

// ResourceMetadata holds the labels and annotations to apply to all managed resources,
// and tracks which annotation keys were removed so they can be cleared from resources.
type ResourceMetadata struct {
	// Labels are applied to all managed resources (e.g. Deployments, Services).
	// Includes default operator labels and any from ControllerConfig.
	Labels map[string]string
	// Annotations are applied to all managed resources. Built from ControllerConfig.Annotations
	// with reserved prefixes (e.g. kubernetes.io/, openshift.io/) filtered out.
	Annotations map[string]string
	// DeletedAnnotationKeys lists annotation keys that were previously applied but are no
	// longer in ControllerConfig.Annotations. Used to remove them from existing resources
	// and to avoid losing track of removals across reconcile retries.
	DeletedAnnotationKeys []string
}

func init() {
	if err := appsv1.AddToScheme(scheme); err != nil {
		panic(err)
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		panic(err)
	}
	if err := networkingv1.AddToScheme(scheme); err != nil {
		panic(err)
	}
	if err := rbacv1.AddToScheme(scheme); err != nil {
		panic(err)
	}
	if err := certmanagerv1.AddToScheme(scheme); err != nil {
		panic(err)
	}
	if err := webhook.AddToScheme(scheme); err != nil {
		panic(err)
	}
	if err := crdv1.AddToScheme(scheme); err != nil {
		panic(err)
	}
}

// ApplyResourceMetadata applies both labels and managed annotations to a resource object.
func ApplyResourceMetadata(obj client.Object, metadata ResourceMetadata) {
	UpdateResourceLabels(obj, metadata.Labels)
	UpdateResourceAnnotations(obj, metadata.Annotations)
}

func UpdateResourceLabels(obj client.Object, labels map[string]string) {
	l := obj.GetLabels()
	if l == nil {
		l = make(map[string]string, len(labels))
	}
	maps.Copy(l, labels)
	obj.SetLabels(l)
}

// UpdateResourceAnnotations merges userAnnotations into the object's existing annotations.
// The tracking of which keys are managed is handled separately on the ExternalSecretsConfig CR
// via UpdateResourceAnnotations.
func UpdateResourceAnnotations(obj client.Object, userAnnotations map[string]string) {
	a := obj.GetAnnotations()
	if a == nil {
		a = make(map[string]string)
	}

	// Merge user annotations
	maps.Copy(a, userAnnotations)
	obj.SetAnnotations(a)
}

func DecodeCertificateObjBytes(objBytes []byte) *certmanagerv1.Certificate {
	obj, err := runtime.Decode(codecs.UniversalDecoder(certmanagerv1.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*certmanagerv1.Certificate)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a Certificate: %T", obj))
	}
	return result
}

func DecodeClusterRoleObjBytes(objBytes []byte) *rbacv1.ClusterRole {
	obj, err := runtime.Decode(codecs.UniversalDecoder(rbacv1.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*rbacv1.ClusterRole)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a ClusterRole: %T", obj))
	}
	return result
}

func DecodeClusterRoleBindingObjBytes(objBytes []byte) *rbacv1.ClusterRoleBinding {
	obj, err := runtime.Decode(codecs.UniversalDecoder(rbacv1.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*rbacv1.ClusterRoleBinding)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a ClusterRoleBinding: %T", obj))
	}
	return result
}

func DecodeDeploymentObjBytes(objBytes []byte) *appsv1.Deployment {
	obj, err := runtime.Decode(codecs.UniversalDecoder(appsv1.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*appsv1.Deployment)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a Deployment: %T", obj))
	}
	return result
}

func DecodeRoleObjBytes(objBytes []byte) *rbacv1.Role {
	obj, err := runtime.Decode(codecs.UniversalDecoder(rbacv1.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*rbacv1.Role)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a Role: %T", obj))
	}
	return result
}

func DecodeRoleBindingObjBytes(objBytes []byte) *rbacv1.RoleBinding {
	obj, err := runtime.Decode(codecs.UniversalDecoder(rbacv1.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*rbacv1.RoleBinding)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a RoleBinding: %T", obj))
	}
	return result
}

func DecodeSecretObjBytes(objBytes []byte) *corev1.Secret {
	obj, err := runtime.Decode(codecs.UniversalDecoder(corev1.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*corev1.Secret)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a Secret: %T", obj))
	}
	return result
}

func DecodeServiceObjBytes(objBytes []byte) *corev1.Service {
	obj, err := runtime.Decode(codecs.UniversalDecoder(corev1.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*corev1.Service)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a Service: %T", obj))
	}
	return result
}

func DecodeServiceAccountObjBytes(objBytes []byte) *corev1.ServiceAccount {
	obj, err := runtime.Decode(codecs.UniversalDecoder(corev1.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*corev1.ServiceAccount)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a ServiceAccount: %T", obj))
	}
	return result
}

func DecodeValidatingWebhookConfigurationObjBytes(objBytes []byte) *webhook.ValidatingWebhookConfiguration {
	obj, err := runtime.Decode(codecs.UniversalDecoder(webhook.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*webhook.ValidatingWebhookConfiguration)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a ValidatingWebhookConfiguration: %T", obj))
	}
	return result
}

func DecodeValidatingAdmissionPolicyObjBytes(objBytes []byte) *webhook.ValidatingAdmissionPolicy {
	obj, err := runtime.Decode(codecs.UniversalDecoder(webhook.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*webhook.ValidatingAdmissionPolicy)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a ValidatingAdmissionPolicy: %T", obj))
	}
	return result
}

func DecodeValidatingAdmissionPolicyBindingObjBytes(objBytes []byte) *webhook.ValidatingAdmissionPolicyBinding {
	obj, err := runtime.Decode(codecs.UniversalDecoder(webhook.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*webhook.ValidatingAdmissionPolicyBinding)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a ValidatingAdmissionPolicyBinding: %T", obj))
	}
	return result
}

func DecodeNetworkPolicyObjBytes(objBytes []byte) *networkingv1.NetworkPolicy {
	obj, err := runtime.Decode(codecs.UniversalDecoder(networkingv1.SchemeGroupVersion), objBytes)
	if err != nil {
		panic(err)
	}
	result, ok := obj.(*networkingv1.NetworkPolicy)
	if !ok {
		panic(fmt.Sprintf("decoded object is not a NetworkPolicy: %T", obj))
	}
	return result
}

func HasObjectChanged(desired, fetched client.Object, metaState *ResourceMetadata) bool {
	if reflect.TypeOf(desired) != reflect.TypeOf(fetched) {
		panic("both objects to be compared must be of same type")
	}

	var objectModified bool
	//nolint:forcetypeassert // Type assertion for fetched is safe - type equality checked the first before switch.
	switch d := desired.(type) {
	case *certmanagerv1.Certificate:
		f := fetched.(*certmanagerv1.Certificate)
		objectModified = certificateSpecModified(d, f)
	case *rbacv1.ClusterRole:
		f := fetched.(*rbacv1.ClusterRole)
		objectModified = rbacRoleRulesModified[*rbacv1.ClusterRole](d, f)
	case *rbacv1.ClusterRoleBinding:
		f := fetched.(*rbacv1.ClusterRoleBinding)
		objectModified = rbacRoleBindingRefModified[*rbacv1.ClusterRoleBinding](d, f) ||
			rbacRoleBindingSubjectsModified[*rbacv1.ClusterRoleBinding](d, f)
	case *appsv1.Deployment:
		f := fetched.(*appsv1.Deployment)
		objectModified = deploymentSpecModified(d, f, metaState)
	case *rbacv1.Role:
		f := fetched.(*rbacv1.Role)
		objectModified = rbacRoleRulesModified[*rbacv1.Role](d, f)
	case *rbacv1.RoleBinding:
		f := fetched.(*rbacv1.RoleBinding)
		objectModified = rbacRoleBindingRefModified[*rbacv1.RoleBinding](d, f) ||
			rbacRoleBindingSubjectsModified[*rbacv1.RoleBinding](d, f)
	case *corev1.Service:
		f := fetched.(*corev1.Service)
		objectModified = serviceSpecModified(d, f)
	case *networkingv1.NetworkPolicy:
		f := fetched.(*networkingv1.NetworkPolicy)
		objectModified = networkPolicySpecModified(d, f)
	case *webhook.ValidatingWebhookConfiguration:
		f := fetched.(*webhook.ValidatingWebhookConfiguration)
		objectModified = validatingWebHookSpecModified(d, f)
	case *webhook.ValidatingAdmissionPolicy:
		f := fetched.(*webhook.ValidatingAdmissionPolicy)
		objectModified = validatingAdmissionPolicySpecModified(d, f)
	case *webhook.ValidatingAdmissionPolicyBinding:
		f := fetched.(*webhook.ValidatingAdmissionPolicyBinding)
		objectModified = validatingAdmissionPolicyBindingSpecModified(d, f)
	case *corev1.ServiceAccount:
		objectModified = false
	default:
		panic(fmt.Sprintf("unsupported object type: %T", desired))
	}

	return objectModified || ObjectMetadataModified(desired, fetched, metaState)
}

func ObjectMetadataModified(desired, fetched client.Object, metaState *ResourceMetadata) bool {
	// Check if labels have changed
	if !reflect.DeepEqual(desired.GetLabels(), fetched.GetLabels()) {
		return true
	}

	// Compare only managed annotation keys to avoid infinite reconcile loops caused by
	// annotations managed by external controllers.
	return annotationMapsModified(desired.GetAnnotations(), fetched.GetAnnotations(), metaState.DeletedAnnotationKeys)
}

// annotationMapsModified checks whether managed annotation keys differ between two annotation maps.
// It returns true if any desired key is missing or has a different value in fetchedAnnotations, or if any
// previously-managed key still exists in fetchedAnnotations but is no longer in the current set.
// Extra annotations in fetchedAnnotations that are not in desiredAnnotations (e.g. added by
// external controllers like deployment.kubernetes.io/revision) are intentionally ignored.
func annotationMapsModified(desiredAnnotations, fetchedAnnotations map[string]string, deletedAnnotationKeys []string) bool {
	for k, v := range desiredAnnotations {
		if fetchedAnnotations[k] != v {
			return true
		}
	}
	for _, k := range deletedAnnotationKeys {
		if _, exists := fetchedAnnotations[k]; exists {
			return true
		}
	}
	return false
}

func certificateSpecModified(desired, fetched *certmanagerv1.Certificate) bool {
	return !reflect.DeepEqual(desired.Spec, fetched.Spec)
}

func deploymentSpecModified(desired, fetched *appsv1.Deployment, metaState *ResourceMetadata) bool {
	if !reflect.DeepEqual(desired.Spec.Replicas, fetched.Spec.Replicas) {
		return true
	}

	if !reflect.DeepEqual(desired.Spec.Selector, fetched.Spec.Selector) {
		return true
	}

	if desired.Spec.Strategy.Type != "" && !reflect.DeepEqual(desired.Spec.Strategy, fetched.Spec.Strategy) {
		return true
	}

	if desired.Spec.MinReadySeconds != fetched.Spec.MinReadySeconds {
		return true
	}

	if desired.Spec.Paused != fetched.Spec.Paused {
		return true
	}

	if desired.Spec.ProgressDeadlineSeconds != nil && !reflect.DeepEqual(desired.Spec.ProgressDeadlineSeconds, fetched.Spec.ProgressDeadlineSeconds) {
		return true
	}

	if desired.Spec.Template.Spec.ServiceAccountName != fetched.Spec.Template.Spec.ServiceAccountName ||
		desired.Spec.Template.Spec.AutomountServiceAccountToken != nil {
		if !reflect.DeepEqual(desired.Spec.Template.Spec.AutomountServiceAccountToken, fetched.Spec.Template.Spec.AutomountServiceAccountToken) {
			return true
		}
	}

	if desired.Spec.Template.Spec.DNSPolicy != "" && desired.Spec.Template.Spec.DNSPolicy != fetched.Spec.Template.Spec.DNSPolicy {
		return true
	}

	if desired.Spec.Template.Spec.HostNetwork != fetched.Spec.Template.Spec.HostNetwork {
		return true
	}

	if !emptyAwareMapEqual(desired.Spec.Template.Labels, fetched.Spec.Template.Labels) {
		return true
	}

	// Check pod template annotations using managed-keys comparison
	if annotationMapsModified(desired.Spec.Template.Annotations, fetched.Spec.Template.Annotations, metaState.DeletedAnnotationKeys) {
		return true
	}

	// Check volumes
	if !volumesEqual(desired.Spec.Template.Spec.Volumes, fetched.Spec.Template.Spec.Volumes) {
		return true
	}

	// NodeSelector/Tolerations/TopologySpreadConstraints are compared unconditionally, all
	// three are settable via advancedOverrides, so desired going from set to nil is a real,
	// user-intended removal that must be detected as a change, not skipped. The empty-aware
	// helpers below exist only to treat a nil and a zero-length desired/fetched value as equal,
	// since reflect.DeepEqual alone does not.
	if !emptyAwareMapEqual(desired.Spec.Template.Spec.NodeSelector, fetched.Spec.Template.Spec.NodeSelector) {
		return true
	}

	if !reflect.DeepEqual(desired.Spec.Template.Spec.Affinity, fetched.Spec.Template.Spec.Affinity) {
		return true
	}

	if !emptyAwareSliceEqual(desired.Spec.Template.Spec.Tolerations, fetched.Spec.Template.Spec.Tolerations) {
		return true
	}

	if !emptyAwareSliceEqual(desired.Spec.Template.Spec.TopologySpreadConstraints, fetched.Spec.Template.Spec.TopologySpreadConstraints) {
		return true
	}

	if desired.Spec.RevisionHistoryLimit != nil && !reflect.DeepEqual(desired.Spec.RevisionHistoryLimit, fetched.Spec.RevisionHistoryLimit) {
		return true
	}

	// Check regular and init containers
	if containersModified(desired.Spec.Template.Spec.Containers, fetched.Spec.Template.Spec.Containers) {
		return true
	}
	if containersModified(desired.Spec.Template.Spec.InitContainers, fetched.Spec.Template.Spec.InitContainers) {
		return true
	}

	return false
}

// containersModified reports whether any container in desired is missing from fetched (matched
// by name) or differs per containerSpecModified. Shared by the Containers and InitContainers
// checks in deploymentSpecModified, which otherwise only differ in which PodSpec field they read.
func containersModified(desired, fetched []corev1.Container) bool {
	if len(desired) != len(fetched) {
		return true
	}
	fetchedByName := make(map[string]*corev1.Container, len(fetched))
	for i := range fetched {
		fetchedByName[fetched[i].Name] = &fetched[i]
	}
	for i := range desired {
		desiredContainer := &desired[i]
		fetchedContainer, exists := fetchedByName[desiredContainer.Name]
		if !exists {
			return true
		}
		if containerSpecModified(desiredContainer, fetchedContainer) {
			return true
		}
	}
	return false
}

func containerSpecModified(desiredContainer, fetchedContainer *corev1.Container) bool {
	// Check basic container properties
	if !reflect.DeepEqual(desiredContainer.Args, fetchedContainer.Args) ||
		desiredContainer.Name != fetchedContainer.Name ||
		desiredContainer.Image != fetchedContainer.Image ||
		desiredContainer.ImagePullPolicy != fetchedContainer.ImagePullPolicy {
		return true
	}

	// Check environment variables (order-insensitive)
	if !envVarsEqual(desiredContainer.Env, fetchedContainer.Env) {
		return true
	}

	// Check ports, protocol and name.
	if len(desiredContainer.Ports) != len(fetchedContainer.Ports) {
		return true
	}
	for _, fetchedPort := range fetchedContainer.Ports {
		matched := false
		for _, desiredPort := range desiredContainer.Ports {
			if fetchedPort.ContainerPort == desiredPort.ContainerPort &&
				portProtocolOrDefault(fetchedPort.Protocol) == portProtocolOrDefault(desiredPort.Protocol) &&
				fetchedPort.Name == desiredPort.Name {
				matched = true
				break
			}
		}
		if !matched {
			return true
		}
	}

	// ReadinessProbe/LivenessProbe checks
	if probeModified(desiredContainer.ReadinessProbe, fetchedContainer.ReadinessProbe) {
		return true
	}
	if probeModified(desiredContainer.LivenessProbe, fetchedContainer.LivenessProbe) {
		return true
	}

	// SecurityContext nil check (fetched may be nil, so compare pointers to avoid a deref panic)
	if desiredContainer.SecurityContext != nil && !reflect.DeepEqual(desiredContainer.SecurityContext, fetchedContainer.SecurityContext) {
		return true
	}

	// Check volume mounts (order-insensitive)
	if !volumeMountsEqual(desiredContainer.VolumeMounts, fetchedContainer.VolumeMounts) {
		return true
	}

	// Check resources
	if !resourceRequirementsEqual(desiredContainer.Resources, fetchedContainer.Resources) {
		return true
	}

	return false
}

// resourceListEqual reports whether two ResourceLists are semantically equal. A resource.Quantity
// holds an internal (value, scale) pair plus a lazily-computed cached string, so two Quantities
// representing the identical value can have different internal representations depending on how
// each was constructed - e.g. a desired value built in-memory straight from the CR's "1000m"
// versus a fetched value reparsed from the API server's canonicalized "1" after a round trip
// through Update/Get. A plain struct comparison would treat those as different even though they
// are the same quantity, so each quantity is compared explicitly via resource.Quantity.Equal
// instead. Nil and zero-length lists are treated as equivalent.
func resourceListEqual(desired, fetched corev1.ResourceList) bool {
	if len(desired) == 0 && len(fetched) == 0 {
		return true
	}
	if len(desired) != len(fetched) {
		return false
	}
	for name, desiredQty := range desired {
		fetchedQty, ok := fetched[name]
		if !ok || !desiredQty.Equal(fetchedQty) {
			return false
		}
	}
	return true
}

// resourceRequirementsEqual reports whether two ResourceRequirements are semantically equal.
// Limits and Requests are compared via resourceListEqual (see its doc comment for why plain
// reflect.DeepEqual on resource.Quantity values is unreliable); Claims has no such quantity
// pitfall, so it is compared with emptyAwareSliceEqual.
func resourceRequirementsEqual(desired, fetched corev1.ResourceRequirements) bool {
	return resourceListEqual(desired.Limits, fetched.Limits) &&
		resourceListEqual(desired.Requests, fetched.Requests) &&
		emptyAwareSliceEqual(desired.Claims, fetched.Claims)
}

// portProtocolOrDefault returns p, or corev1.ProtocolTCP if p is empty. ContainerPort.Protocol
// is optional and defaults to TCP server-side, so a fetched object (always round-tripped
// through the API server) reports "TCP" for a port that omitted it, while an in-memory desired
// object that never went through defaulting would still show "". Comparing through this
// normalizer instead of comparing the raw fields directly avoids that pair looking like a
// mismatch.
func portProtocolOrDefault(p corev1.Protocol) corev1.Protocol {
	if p == "" {
		return corev1.ProtocolTCP
	}
	return p
}

// probeModified compares desired and fetched probes on nil-ness and, for HTTPGet probes, the
// request path.
func probeModified(desired, fetched *corev1.Probe) bool {
	if (desired == nil) != (fetched == nil) {
		return true
	}
	if desired == nil || fetched == nil {
		return false
	}
	if (desired.HTTPGet == nil) != (fetched.HTTPGet == nil) {
		return true
	}
	if desired.HTTPGet != nil && fetched.HTTPGet != nil && desired.HTTPGet.Path != fetched.HTTPGet.Path {
		return true
	}
	return false
}

// slicesEqualUnordered reports whether desired and fetched contain the same elements.
// less defines a strict ordering used to sort copies before comparing with reflect.DeepEqual.
func slicesEqualUnordered[T any](desired, fetched []T, less func(a, b T) int) bool {
	if len(desired) != len(fetched) {
		return false
	}
	if len(desired) == 0 {
		return true
	}

	desiredSorted := slices.Clone(desired)
	fetchedSorted := slices.Clone(fetched)
	slices.SortFunc(desiredSorted, less)
	slices.SortFunc(fetchedSorted, less)
	return reflect.DeepEqual(desiredSorted, fetchedSorted)
}

func envVarLess(a, b corev1.EnvVar) int {
	return cmp.Compare(a.Name, b.Name)
}

func volumeMountLess(a, b corev1.VolumeMount) int {
	return cmp.Compare(a.Name, b.Name)
}

// envVarsEqual reports whether two env var slices are semantically equal.
// Comparison is order-insensitive; copies are sorted before reflect.DeepEqual.
func envVarsEqual(desired, fetched []corev1.EnvVar) bool {
	return slicesEqualUnordered(desired, fetched, envVarLess)
}

// volumeMountsEqual reports whether two volume mount slices are semantically equal.
// Comparison is order-insensitive; copies are sorted before reflect.DeepEqual.
func volumeMountsEqual(desired, fetched []corev1.VolumeMount) bool {
	return slicesEqualUnordered(desired, fetched, volumeMountLess)
}

// emptyAwareSliceEqual reports whether two slices are equal, treating nil and zero-length
// slices as equivalent - unlike reflect.DeepEqual, which treats a nil slice and an empty
// non-nil slice as unequal.
func emptyAwareSliceEqual[T any](desired, fetched []T) bool {
	if len(desired) == 0 && len(fetched) == 0 {
		return true
	}
	return reflect.DeepEqual(desired, fetched)
}

// emptyAwareMapEqual reports whether two maps are equal, treating nil and zero-length maps
// as equivalent - unlike reflect.DeepEqual, which treats a nil map and an empty non-nil map
// as unequal.
func emptyAwareMapEqual[K comparable, V any](desired, fetched map[K]V) bool {
	if len(desired) == 0 && len(fetched) == 0 {
		return true
	}
	return reflect.DeepEqual(desired, fetched)
}

func volumesEqual(desired, fetched []corev1.Volume) bool {
	if len(desired) == 0 && len(fetched) == 0 {
		return true
	}
	if len(desired) != len(fetched) {
		return false
	}

	// Create a map of fetched volumes by name for easier lookup
	fetchedMap := make(map[string]corev1.Volume)
	for _, v := range fetched {
		fetchedMap[v.Name] = v
	}

	// Check each desired volume exists and matches in fetched
	for _, desiredVol := range desired {
		fetchedVol, exists := fetchedMap[desiredVol.Name]
		if !exists {
			return false
		}

		// Compare volume sources
		// Check ConfigMap volume
		if desiredVol.ConfigMap != nil {
			if fetchedVol.ConfigMap == nil {
				return false
			}
			if desiredVol.ConfigMap.Name != fetchedVol.ConfigMap.Name {
				return false
			}
		}

		// Check Secret volume
		if desiredVol.Secret != nil {
			if fetchedVol.Secret == nil {
				return false
			}
			if desiredVol.Secret.SecretName != fetchedVol.Secret.SecretName {
				return false
			}
			if !reflect.DeepEqual(desiredVol.Secret.Items, fetchedVol.Secret.Items) {
				return false
			}
		}

		// Check EmptyDir volume
		if desiredVol.EmptyDir != nil {
			if fetchedVol.EmptyDir == nil {
				return false
			}
		}

		// Add other volume types as needed (PVC, HostPath, etc.)
	}

	return true
}

func serviceSpecModified(desired, fetched *corev1.Service) bool {
	if desired.Spec.Type != fetched.Spec.Type ||
		!reflect.DeepEqual(desired.Spec.Ports, fetched.Spec.Ports) ||
		!reflect.DeepEqual(desired.Spec.Selector, fetched.Spec.Selector) {
		return true
	}

	return false
}

func networkPolicySpecModified(desired, fetched *networkingv1.NetworkPolicy) bool {
	if !reflect.DeepEqual(desired.Spec.PodSelector, fetched.Spec.PodSelector) ||
		!reflect.DeepEqual(desired.Spec.PolicyTypes, fetched.Spec.PolicyTypes) ||
		!reflect.DeepEqual(desired.Spec.Ingress, fetched.Spec.Ingress) ||
		!reflect.DeepEqual(desired.Spec.Egress, fetched.Spec.Egress) {
		return true
	}

	return false
}

func rbacRoleRulesModified[Object *rbacv1.Role | *rbacv1.ClusterRole](desired, fetched Object) bool {
	//nolint:forcetypeassert // Type assertion is safe - generic constraint guarantees type match
	switch any(desired).(type) {
	case *rbacv1.ClusterRole:
		return !reflect.DeepEqual(any(desired).(*rbacv1.ClusterRole).Rules, any(fetched).(*rbacv1.ClusterRole).Rules)
	case *rbacv1.Role:
		return !reflect.DeepEqual(any(desired).(*rbacv1.Role).Rules, any(fetched).(*rbacv1.Role).Rules)
	default:
		panic(fmt.Sprintf("unsupported object type %T", desired))
	}
}

func rbacRoleBindingRefModified[Object *rbacv1.RoleBinding | *rbacv1.ClusterRoleBinding](desired, fetched Object) bool {
	//nolint:forcetypeassert // Type assertion is safe - generic constraint guarantees type match
	switch any(desired).(type) {
	case *rbacv1.ClusterRoleBinding:
		return !reflect.DeepEqual(any(desired).(*rbacv1.ClusterRoleBinding).RoleRef, any(fetched).(*rbacv1.ClusterRoleBinding).RoleRef)
	case *rbacv1.RoleBinding:
		return !reflect.DeepEqual(any(desired).(*rbacv1.RoleBinding).RoleRef, any(fetched).(*rbacv1.RoleBinding).RoleRef)
	default:
		panic(fmt.Sprintf("unsupported object type %T", desired))
	}
}

func rbacRoleBindingSubjectsModified[Object *rbacv1.RoleBinding | *rbacv1.ClusterRoleBinding](desired, fetched Object) bool {
	//nolint:forcetypeassert // Type assertion is safe - generic constraint guarantees type match
	switch any(desired).(type) {
	case *rbacv1.ClusterRoleBinding:
		return !reflect.DeepEqual(any(desired).(*rbacv1.ClusterRoleBinding).Subjects, any(fetched).(*rbacv1.ClusterRoleBinding).Subjects)
	case *rbacv1.RoleBinding:
		return !reflect.DeepEqual(any(desired).(*rbacv1.RoleBinding).Subjects, any(fetched).(*rbacv1.RoleBinding).Subjects)
	default:
		panic(fmt.Sprintf("unsupported object type %T", desired))
	}
}

func validatingAdmissionPolicySpecModified(desired, fetched *webhook.ValidatingAdmissionPolicy) bool {
	return !reflect.DeepEqual(desired.Spec, fetched.Spec)
}

func validatingAdmissionPolicyBindingSpecModified(desired, fetched *webhook.ValidatingAdmissionPolicyBinding) bool {
	return !reflect.DeepEqual(desired.Spec, fetched.Spec)
}

func validatingWebHookSpecModified(desired, fetched *webhook.ValidatingWebhookConfiguration) bool {
	if len(desired.Webhooks) != len(fetched.Webhooks) {
		return true
	}

	fetchedWebhooksMap := make(map[string]webhook.ValidatingWebhook)
	for _, wh := range fetched.Webhooks {
		fetchedWebhooksMap[wh.Name] = wh
	}

	for _, desiredWh := range desired.Webhooks {
		fetchedWh, ok := fetchedWebhooksMap[desiredWh.Name]
		if !ok {
			return true
		}

		if !reflect.DeepEqual(desiredWh.SideEffects, fetchedWh.SideEffects) ||
			!reflect.DeepEqual(desiredWh.TimeoutSeconds, fetchedWh.TimeoutSeconds) ||
			!reflect.DeepEqual(desiredWh.AdmissionReviewVersions, fetchedWh.AdmissionReviewVersions) ||
			!reflect.DeepEqual(desiredWh.ClientConfig.Service.Name, fetchedWh.ClientConfig.Service.Name) ||
			!reflect.DeepEqual(desiredWh.ClientConfig.Service.Path, fetchedWh.ClientConfig.Service.Path) ||
			!reflect.DeepEqual(desiredWh.Rules, fetchedWh.Rules) {
			return true
		}
	}

	return false
}

// ParseBool is for parsing a string value as a boolean value. This is very specific to the values
// read from CR which allows only `true` or `false` as values.
func ParseBool(val string) bool {
	return val == "true"
}

// EvalMode is for evaluating the Mode values and return a boolean. This is very specific to the values
// read from CR which allows only `Enabled`, `Disabled` or `DisabledAndCleanup` as values. Returns
// true when has `Enabled` and false for every other value.
func EvalMode(val operatorv1alpha1.Mode) bool {
	return val == operatorv1alpha1.Enabled
}

// IsFeatureEnabled reports whether the named feature is active on the ExternalSecretsManager.
// When the feature is absent, esm is nil, or mode is not Enabled, false is returned.
func IsFeatureEnabled(esm *operatorv1alpha1.ExternalSecretsManager, name operatorv1alpha1.FeatureName) bool {
	if esm == nil {
		return false
	}

	for _, feature := range esm.Spec.Features {
		if feature.Name != name {
			continue
		}
		return EvalMode(feature.Mode)
	}

	return false
}

// IsESMSpecEmpty returns whether ExternalSecretsManager CR Spec is empty.
func IsESMSpecEmpty(esm *operatorv1alpha1.ExternalSecretsManager) bool {
	return esm != nil && !reflect.DeepEqual(esm.Spec, operatorv1alpha1.ExternalSecretsManagerSpec{})
}

// IsInjectCertManagerAnnotationEnabled is for check if add cert-manager annotation is enabled.
func IsInjectCertManagerAnnotationEnabled(esc *operatorv1alpha1.ExternalSecretsConfig) bool {
	return esc.Spec.ControllerConfig.CertProvider != nil &&
		esc.Spec.ControllerConfig.CertProvider.CertManager != nil &&
		ParseBool(esc.Spec.ControllerConfig.CertProvider.CertManager.InjectAnnotations)
}

// AddFinalizer adds finalizer to the passed resource object.
func AddFinalizer(ctx context.Context, obj client.Object, opClient operatorclient.CtrlClient, finalizer string) error {
	namespacedName := client.ObjectKeyFromObject(obj)
	if !controllerutil.ContainsFinalizer(obj, finalizer) {
		if !controllerutil.AddFinalizer(obj, finalizer) {
			return fmt.Errorf("failed to create %q object with finalizers added", namespacedName)
		}

		if err := opClient.UpdateWithRetry(ctx, obj); err != nil {
			return fmt.Errorf("failed to add finalizers on %q with %w", namespacedName, err)
		}

		switch o := obj.(type) {
		case *operatorv1alpha1.ExternalSecretsManager:
			updated := &operatorv1alpha1.ExternalSecretsManager{}
			if err := opClient.Get(ctx, namespacedName, updated); err != nil {
				return fmt.Errorf("failed to fetch %q after updating finalizers: %w", namespacedName, err)
			}
			updated.DeepCopyInto(o)
		case *operatorv1alpha1.ExternalSecretsConfig:
			updated := &operatorv1alpha1.ExternalSecretsConfig{}
			if err := opClient.Get(ctx, namespacedName, updated); err != nil {
				return fmt.Errorf("failed to fetch %q after updating finalizers: %w", namespacedName, err)
			}
			updated.DeepCopyInto(o)
		default:
			return fmt.Errorf("adding finalizer to %T object not handled", obj)
		}
		return nil
	}
	return nil
}

// RemoveFinalizer removes finalizers added from the passed resource object.
func RemoveFinalizer(ctx context.Context, obj client.Object, opClient operatorclient.CtrlClient, finalizer string) error {
	namespacedName := client.ObjectKeyFromObject(obj)
	if controllerutil.ContainsFinalizer(obj, finalizer) {
		if !controllerutil.RemoveFinalizer(obj, finalizer) {
			return fmt.Errorf("failed to remove finalizers on %q", namespacedName)
		}

		if err := opClient.UpdateWithRetry(ctx, obj); err != nil {
			return fmt.Errorf("update failed to remove finalizers on %q: %w", namespacedName, err)
		}
		return nil
	}
	return nil
}

// Do is same as sync.Once.Do, which calls the passed func f only once
// until Now is reset.
// Do calls f() only once until Reset is called, similar to sync.Once.Do.
// Uses double-checked locking to ensure thread-safety.
func (n *Now) Do(f func()) {
	if n.done.Load() == 0 {
		n.Lock()
		defer n.Unlock()
		if n.done.Load() == 0 {
			defer n.done.Store(1)
			f()
		}
	}
}

// Reset is for allowing the Do method to call the func f again.
func (n *Now) Reset() {
	n.Lock()
	defer n.Unlock()

	n.done.Store(0)
}

// RemoveObsoleteAnnotations removes DeletedAnnotationKeys from the object's metadata and,
// for types that have a pod template (e.g. Deployment), from the pod template as well.
// Common behavior (object-level annotations) runs for all types; the switch adds type-specific
// behavior (e.g. pod spec template) without duplicating the common path.
func RemoveObsoleteAnnotations(obj client.Object, resourceMetadata ResourceMetadata) {
	if len(resourceMetadata.DeletedAnnotationKeys) == 0 {
		return
	}

	// Common: remove obsolete keys from object metadata for every type.
	annotations := obj.GetAnnotations()
	obj.SetAnnotations(removeObsoleteAnnotations(annotations, resourceMetadata.DeletedAnnotationKeys))

	// Type-specific: also remove from pod template annotations where applicable.
	switch o := obj.(type) {
	case *appsv1.Deployment:
		template := &o.Spec.Template
		annotations := template.GetAnnotations()
		template.SetAnnotations(removeObsoleteAnnotations(annotations, resourceMetadata.DeletedAnnotationKeys))
	}
}

func removeObsoleteAnnotations(annotations map[string]string, deletedAnnots []string) map[string]string {
	for _, k := range deletedAnnots {
		delete(annotations, k)
	}
	return annotations
}

// AddManagedMetadataAnnotation updates the CR's ManagedAnnotationsKey annotation to the
// current list of ControllerConfig.Annotations keys (base64-encoded JSON). It reads the
// previously stored keys to detect changes, then writes the new keys and returns whether
// the CR needs to be updated (so the caller can call UpdateWithRetry at the end of reconcile).
func AddManagedMetadataAnnotation(obj client.Object, annotationKeyName string, resourceMetadata ResourceMetadata) (bool, error) {
	a := obj.GetAnnotations()
	if a == nil {
		a = make(map[string]string)
	}

	keys := make([]string, 0, len(resourceMetadata.Annotations))
	for k := range resourceMetadata.Annotations {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	existingAnnotationKeys, err := GetPreviouslyAppliedAnnotationKeys(a, annotationKeyName)
	if err != nil {
		return false, fmt.Errorf("failed to read previously applied annotation keys: %w", err)
	}

	needsUpdate := len(existingAnnotationKeys) != len(resourceMetadata.Annotations) || len(resourceMetadata.DeletedAnnotationKeys) != 0
	if needsUpdate {
		a[annotationKeyName], err = EncodeDataToB64Json(keys)
		if err != nil {
			return false, fmt.Errorf("failed to encode managed annotation keys: %w", err)
		}
		obj.SetAnnotations(a)
	}

	return needsUpdate, nil
}

// GetPreviouslyAppliedAnnotationKeys returns the list of annotation keys stored in the CR's
// ManagedAnnotationsKey annotation (base64-encoded JSON) which were applied in previous
// reconciliation. Returns nil, nil when the annotation is missing or empty.
func GetPreviouslyAppliedAnnotationKeys(annotations map[string]string, annotationKeyName string) ([]string, error) {
	if annotations == nil {
		return nil, nil
	}

	val, ok := annotations[annotationKeyName]
	if !ok || val == "" {
		return nil, nil
	}
	data, err := DecodeDataFromB64Json([]byte(val))
	if err != nil {
		return nil, fmt.Errorf("failed to base64-decode %q annotation value: %w", annotationKeyName, err)
	}
	var keys []string
	if err := json.Unmarshal(data, &keys); err != nil {
		return nil, fmt.Errorf("failed to unmarshal %q annotation value as JSON list: %w", annotationKeyName, err)
	}
	return keys, nil
}

// EncodeDataToB64Json marshals the given value to JSON and returns its base64-encoded string.
// Used for the ManagedAnnotationsKey annotation value (list of managed annotation keys).
func EncodeDataToB64Json(data any) (string, error) {
	jsonBytes, err := json.Marshal(data)
	if err != nil {
		return "", fmt.Errorf("json marshal: %w", err)
	}
	return base64.StdEncoding.EncodeToString(jsonBytes), nil
}

// DecodeDataFromB64Json decodes base64-encoded data and returns the raw bytes. Used to read the
// ManagedAnnotationsKey annotation value before JSON-unmarshaling the list of keys.
// The destination slice must be pre-allocated with at least DecodedLen(len(data)) bytes
// so base64.Decode can write into it; otherwise Decode writes nothing and returns empty.
func DecodeDataFromB64Json(data []byte) ([]byte, error) {
	decodedData := make([]byte, base64.StdEncoding.DecodedLen(len(data)))
	n, err := base64.StdEncoding.Decode(decodedData, data)
	if err != nil {
		return nil, fmt.Errorf("base64 decode: %w", err)
	}
	return decodedData[:n], nil
}
