package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// SecretBindingSpec defines SPIFFE-based access control for a secret
type SecretBindingSpec struct {
	// secretRef references the secret to expose
	// +kubebuilder:validation:Required
	SecretRef SecretBindingSecretRef `json:"secretRef"`

	// accessPolicy defines who can access this secret
	// +kubebuilder:validation:Required
	AccessPolicy AccessPolicy `json:"accessPolicy"`
}

// SecretBindingSecretRef references a secret and optionally specific keys
type SecretBindingSecretRef struct {
	// name of the Secret
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// keys is an optional list of keys to expose (empty = all keys)
	// +kubebuilder:validation:Optional
	Keys []string `json:"keys,omitempty"`
}

// AccessPolicy defines which SPIFFE identities can access the secret
type AccessPolicy struct {
	// allowedSPIFFEIDs is a list of exact SPIFFE IDs that are authorized
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinItems=1
	AllowedSPIFFEIDs []string `json:"allowedSPIFFEIDs"`
}

// SecretBindingStatus defines the observed state of SecretBinding
type SecretBindingStatus struct {
	// conditions represent the latest available observations
	// +kubebuilder:validation:Optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced

// SecretBinding defines SPIFFE-based access control for secrets
type SecretBinding struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SecretBindingSpec   `json:"spec,omitempty"`
	Status SecretBindingStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SecretBindingList contains a list of SecretBinding
type SecretBindingList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SecretBinding `json:"items"`
}

func init() {
	SchemeBuilder.Register(&SecretBinding{}, &SecretBindingList{})
}
