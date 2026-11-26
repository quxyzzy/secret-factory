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
	// +kubebuilder:validation:Enum="";Opaque;kubernetes.io/basic-auth;kubernetes.io/ssh-auth;kubernetes.io/tls;kubernetes.io/dockercfg;kubernetes.io/dockerconfigjson
	// +kubebuilder:default=Opaque
	SecretType corev1.SecretType `json:"secretType,omitempty"`

	// immutable is whether the secret should be immutable after creation
	// +kubebuilder:validation:Optional
	Immutable *bool `json:"immutable,omitempty"`

	// keys is the list of keys to generate for this secret
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinItems=1
	// +kubebuilder:validation:MaxItems=64
	Keys []KeySpec `json:"keys"`

	// policy controls how the secret is created and managed
	// +kubebuilder:validation:Optional
	Policy PolicySpec `json:"policy,omitempty"`

	// rotation defines the rotation policy for this secret
	// +kubebuilder:validation:Optional
	Rotation *RotationSpec `json:"rotation,omitempty"`

	// secretMetadata adds labels and annotations to the generated Secret, e.g.
	// cnpg.io/reload for CNPG to pick up changes. Additive: keys removed here are
	// not removed from an existing Secret. The secretfactory.io/ prefix is reserved.
	// +kubebuilder:validation:Optional
	SecretMetadata *SecretMetadata `json:"secretMetadata,omitempty"`
}

// SecretMetadata holds extra metadata applied to the generated Secret
// +kubebuilder:validation:XValidation:rule="!has(self.labels) || self.labels.all(k, !k.startsWith('secretfactory.io/'))",message="labels must not use the reserved secretfactory.io/ prefix"
// +kubebuilder:validation:XValidation:rule="!has(self.annotations) || self.annotations.all(k, !k.startsWith('secretfactory.io/'))",message="annotations must not use the reserved secretfactory.io/ prefix"
type SecretMetadata struct {
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:MaxProperties=32
	Labels map[string]string `json:"labels,omitempty"`

	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:MaxProperties=32
	Annotations map[string]string `json:"annotations,omitempty"`
}

// KeySpec defines a single key to generate in the secret
// +kubebuilder:validation:XValidation:rule="has(self.generator) != has(self.secretClass)",message="exactly one of generator or secretClass must be set"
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

// SecretClassReference points to a SecretClass in the same namespace as the SecretClaim
type SecretClassReference struct {
	// name of the SecretClass
	// +kubebuilder:validation:Required
	Name string `json:"name"`
}

// GeneratorConfig defines how to generate a secret value
// +kubebuilder:validation:XValidation:rule="[has(self.random),has(self.password),has(self.template),has(self.copy),has(self.bao),has(self.dcrClient)].filter(x, x).size() == 1",message="exactly one of random, password, template, copy, bao, dcrClient must be set"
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

	// bao fetches a value from OpenBao KV using Kubernetes auth
	// +kubebuilder:validation:Optional
	Bao *BaoGenerator `json:"bao,omitempty"`

	// dcrClient registers an OIDC Dynamic Client and returns client_id + client_secret
	// +kubebuilder:validation:Optional
	DcrClient *DcrClientGenerator `json:"dcrClient,omitempty"`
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
	// template is the template string with variable placeholders.
	// Variables are referenced as {{.KeyName}} or {{ .KeyName }} (optional whitespace,
	// leading dot required) and replaced with values from other keys. No other template
	// syntax (if/range/printf/etc.) is supported.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=16384
	Template string `json:"template"`
}

// CopyGenerator copies a value from another secret
type CopyGenerator struct {
	// namespace is the namespace containing the source secret
	// Can only copy from namespaces allowed by the policy
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Namespace string `json:"namespace"`

	// name is the name of the source secret
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Name string `json:"name"`

	// key is the key within the source secret to copy
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Key string `json:"key"`
}

// BaoGenerator fetches a value from OpenBao KV using Kubernetes service account auth
// +kubebuilder:validation:XValidation:rule="!self.path.contains('..') && !self.path.startsWith('/') && !self.path.contains('//')",message="path must not contain '..', a leading '/', or '//'"
type BaoGenerator struct {
	// path is the KV path to read (e.g., "kv/data/myapp/config"); must be a path the
	// operator policy allows for the claim's namespace. KV v2 paths (containing
	// "/data/") have their data.data envelope unwrapped automatically.
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=512
	Path string `json:"path"`

	// key is the field name within the KV secret to return
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	Key string `json:"key"`
}

// DcrClientGenerator registers an OIDC Dynamic Client (RFC 7591) and returns JSON
// containing client_id and client_secret
type DcrClientGenerator struct {
	// provider is the name of a DCR provider defined in the operator policy config
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	Provider string `json:"provider"`

	// clientName is the human-readable name for the OIDC client
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	ClientName string `json:"clientName"`

	// redirectURIs is the list of allowed redirect URIs for the OIDC client
	// +kubebuilder:validation:Optional
	RedirectURIs []string `json:"redirectURIs,omitempty"`

	// grantTypes is the list of OAuth2 grant types to request
	// +kubebuilder:validation:Optional
	GrantTypes []string `json:"grantTypes,omitempty"`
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
// +kubebuilder:validation:XValidation:rule="!has(self.maxAge) || duration(self.maxAge) >= duration('1h')",message="maxAge must be at least 1h"
type RotationSpec struct {
	// schedule is a cron expression for rotation (e.g., "0 0 1 * *" for monthly)
	// Mutually exclusive with maxAge
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:MaxLength=128
	Schedule string `json:"schedule,omitempty"`

	// maxAge is the maximum duration before rotation (e.g., "2160h" for 90 days); minimum 1h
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
