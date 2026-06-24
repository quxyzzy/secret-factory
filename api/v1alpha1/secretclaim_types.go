package v1alpha1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// SecretClaimSpec defines the desired state of SecretClaim
type SecretClaimSpec struct {
	// secretName is the name of the Secret to create
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	SecretName string `json:"secretName"`

	// secretType is the type of the secret (e.g., Opaque, kubernetes.io/basic-auth)
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:Enum="";Opaque;kubernetes.io/basic-auth;kubernetes.io/ssh-auth;kubernetes.io/tls;bootstrap.kubernetes.io/token;kubernetes.io/dockercfg;kubernetes.io/dockerconfigjson;kubernetes.io/service-account-token
	// +kubebuilder:default=Opaque
	SecretType corev1.SecretType `json:"secretType,omitempty"`

	// immutable is whether the secret should be immutable after creation
	// +kubebuilder:validation:Optional
	Immutable *bool `json:"immutable,omitempty"`

	// keys is the list of keys to generate for this secret
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinItems=1
	Keys []KeySpec `json:"keys"`

	// policy controls how the secret is created and managed
	// +kubebuilder:validation:Optional
	Policy PolicySpec `json:"policy,omitempty"`

	// rotation defines the rotation policy for this secret
	// +kubebuilder:validation:Optional
	Rotation *RotationSpec `json:"rotation,omitempty"`
}

// KeySpec defines a single key to generate in the secret
type KeySpec struct {
	// name is the key name in the secret data map
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// generator defines how to generate the value for this key
	// Mutually exclusive with secretClass
	// +kubebuilder:validation:Optional
	Generator *GeneratorConfig `json:"generator,omitempty"`

	// secretClass references a SecretClass for generator configuration
	// Mutually exclusive with generator
	// +kubebuilder:validation:Optional
	SecretClass *SecretClassReference `json:"secretClass,omitempty"`
}

// SecretClassReference points to a SecretClass
type SecretClassReference struct {
	// name of the SecretClass
	// +kubebuilder:validation:Required
	Name string `json:"name"`

	// namespace of the SecretClass (optional, defaults to SecretClaim namespace)
	// +kubebuilder:validation:Optional
	Namespace string `json:"namespace,omitempty"`
}

// GeneratorConfig defines how to generate a secret value
type GeneratorConfig struct {
	// random generates a random string of specified length
	// +kubebuilder:validation:Optional
	Random *RandomGenerator `json:"random,omitempty"`

	// password generates a random password with character constraints
	// +kubebuilder:validation:Optional
	Password *PasswordGenerator `json:"password,omitempty"`

	// template generates a value from a template string
	// +kubebuilder:validation:Optional
	Template *TemplateGenerator `json:"template,omitempty"`

	// copy copies a value from another secret
	// +kubebuilder:validation:Optional
	Copy *CopyGenerator `json:"copy,omitempty"`
}

// RandomGenerator generates random byte sequences
type RandomGenerator struct {
	// length is the number of bytes to generate
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=65536
	Length int32 `json:"length"`

	// encoding specifies the output encoding (raw, hex, base64)
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:Enum=raw;hex;base64
	// +kubebuilder:default=base64
	Encoding string `json:"encoding,omitempty"`
}

// PasswordGenerator generates random passwords
type PasswordGenerator struct {
	// length is the number of characters in the password
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:Minimum=8
	// +kubebuilder:validation:Maximum=65536
	Length int32 `json:"length"`

	// includeUppercase adds uppercase letters to the character set
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=true
	IncludeUppercase *bool `json:"includeUppercase,omitempty"`

	// includeLowercase adds lowercase letters to the character set
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=true
	IncludeLowercase *bool `json:"includeLowercase,omitempty"`

	// includeNumbers adds numeric digits to the character set
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=true
	IncludeNumbers *bool `json:"includeNumbers,omitempty"`

	// includeSymbols adds special symbols to the character set
	// +kubebuilder:validation:Optional
	// +kubebuilder:default=false
	IncludeSymbols *bool `json:"includeSymbols,omitempty"`

	// excludeCharacters is a list of characters to exclude from generation
	// +kubebuilder:validation:Optional
	ExcludeCharacters *string `json:"excludeCharacters,omitempty"`
}

// TemplateGenerator generates values from template strings
type TemplateGenerator struct {
	// template is the template string with variable placeholders
	// Variables are referenced as {{.KeyName}} and replaced with values from other keys
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Template string `json:"template"`
}

// CopyGenerator copies a value from another secret
type CopyGenerator struct {
	// namespace is the namespace containing the source secret
	// Can only copy from namespaces allowed by the policy
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Namespace string `json:"namespace"`

	// name is the name of the source secret
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`

	// key is the key within the source secret to copy
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	Key string `json:"key"`
}

// PolicySpec controls secret creation and management behavior
type PolicySpec struct {
	// createMode determines how the secret is created
	// IfNotExists: only create if it doesn't already exist
	// Always: update the secret on every reconciliation
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:Enum=IfNotExists;Always
	// +kubebuilder:default=IfNotExists
	CreateMode string `json:"createMode,omitempty"`

	// allowCopyFrom is a list of namespaces from which the copy generator can read secrets
	// If empty, only same-namespace copies are allowed; cross-namespace copies require the source namespace to be listed
	// +kubebuilder:validation:Optional
	AllowCopyFrom []string `json:"allowCopyFrom,omitempty"`
}

// RotationSpec defines when secrets should be rotated
type RotationSpec struct {
	// schedule is a cron expression for rotation (e.g., "0 0 1 * *" for monthly)
	// Mutually exclusive with maxAge
	// +kubebuilder:validation:Optional
	Schedule string `json:"schedule,omitempty"`

	// maxAge is the maximum duration before rotation (e.g., "2160h" for 90 days)
	// Mutually exclusive with schedule
	// +kubebuilder:validation:Optional
	MaxAge string `json:"maxAge,omitempty"`
}

// RotationStatus tracks the state of secret rotation
type RotationStatus struct {
	// lastRotation is when the secret was last rotated
	// +kubebuilder:validation:Optional
	LastRotation *metav1.Time `json:"lastRotation,omitempty"`

	// nextRotation is when the next rotation is due
	// +kubebuilder:validation:Optional
	NextRotation *metav1.Time `json:"nextRotation,omitempty"`

	// rotationCount is the total number of rotations performed
	// +kubebuilder:validation:Optional
	RotationCount int64 `json:"rotationCount,omitempty"`
}

// SecretClaimStatus defines the observed state of SecretClaim
type SecretClaimStatus struct {
	// conditions represent the latest available observations of the SecretClaim's state
	// +kubebuilder:validation:Optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// observedGeneration reflects the generation of the most recently observed SecretClaim
	// +kubebuilder:validation:Optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// secretRef is a reference to the Secret created by this SecretClaim
	// +kubebuilder:validation:Optional
	SecretRef *corev1.LocalObjectReference `json:"secretRef,omitempty"`

	// rotation tracks rotation state
	// +kubebuilder:validation:Optional
	Rotation *RotationStatus `json:"rotation,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Secret Name",type=string,JSONPath=`.spec.secretName`
// +kubebuilder:printcolumn:name="Secret Type",type=string,JSONPath=`.spec.secretType`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.conditions[?(@.type=="Ready")].status`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// SecretClaim is the Schema for the secretclaims API
type SecretClaim struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SecretClaimSpec   `json:"spec,omitempty"`
	Status SecretClaimStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SecretClaimList contains a list of SecretClaim
type SecretClaimList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SecretClaim `json:"items"`
}

func init() {
	SchemeBuilder.Register(&SecretClaim{}, &SecretClaimList{})
}
