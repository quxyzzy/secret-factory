package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// SecretClassSpec defines a reusable generator configuration
type SecretClassSpec struct {
	// generator defines how to generate secret values
	// +kubebuilder:validation:Required
	Generator GeneratorConfig `json:"generator"`
}

// SecretClassStatus defines the observed state of SecretClass
type SecretClassStatus struct {
	// conditions represent the latest available observations of SecretClass's state
	// +kubebuilder:validation:Optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced

// SecretClass is a reusable generator configuration template
type SecretClass struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SecretClassSpec   `json:"spec,omitempty"`
	Status SecretClassStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SecretClassList contains a list of SecretClass
type SecretClassList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SecretClass `json:"items"`
}

func init() {
	SchemeBuilder.Register(&SecretClass{}, &SecretClassList{})
}
