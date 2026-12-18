package common

import (
	"testing"

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
)

func TestValidatingAdmissionPolicyObjectChanged(t *testing.T) {
	t.Parallel()

	fail := admissionregistrationv1.Fail
	ignore := admissionregistrationv1.Ignore
	base := func() *admissionregistrationv1.ValidatingAdmissionPolicy {
		return &admissionregistrationv1.ValidatingAdmissionPolicy{
			Spec: admissionregistrationv1.ValidatingAdmissionPolicySpec{
				FailurePolicy: &fail,
				Validations: []admissionregistrationv1.Validation{
					{Expression: "!variables.ambient"},
				},
			},
		}
	}

	t.Run("status only change is ignored", func(t *testing.T) {
		t.Parallel()
		desired := base()
		fetched := base()
		fetched.Status.ObservedGeneration = 4
		if HasObjectChanged(desired, fetched) {
			t.Fatal("expected status-only difference to be ignored")
		}
	})

	t.Run("spec change is detected", func(t *testing.T) {
		t.Parallel()
		desired := base()
		fetched := base()
		fetched.Spec.FailurePolicy = &ignore
		if !HasObjectChanged(desired, fetched) {
			t.Fatal("expected failurePolicy change to be detected")
		}
	})

	t.Run("binding resourceVersion is ignored", func(t *testing.T) {
		t.Parallel()
		desired := &admissionregistrationv1.ValidatingAdmissionPolicyBinding{
			Spec: admissionregistrationv1.ValidatingAdmissionPolicyBindingSpec{
				PolicyName:        "eso-vault-require-explicit-k8s-auth",
				ValidationActions: []admissionregistrationv1.ValidationAction{admissionregistrationv1.Deny},
			},
		}
		fetched := desired.DeepCopy()
		fetched.SetResourceVersion("9")
		if HasObjectChanged(desired, fetched) {
			t.Fatal("expected resourceVersion-only difference to be ignored")
		}
	})

	t.Run("binding validation action change is detected", func(t *testing.T) {
		t.Parallel()
		desired := &admissionregistrationv1.ValidatingAdmissionPolicyBinding{
			Spec: admissionregistrationv1.ValidatingAdmissionPolicyBindingSpec{
				PolicyName:        "eso-vault-require-explicit-k8s-auth",
				ValidationActions: []admissionregistrationv1.ValidationAction{admissionregistrationv1.Deny},
			},
		}
		fetched := desired.DeepCopy()
		fetched.Spec.ValidationActions = []admissionregistrationv1.ValidationAction{admissionregistrationv1.Audit}
		if !HasObjectChanged(desired, fetched) {
			t.Fatal("expected validationActions change to be detected")
		}
	})
}
