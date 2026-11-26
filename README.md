# SecretFactory

A Kubernetes operator for declarative secret generation and management.

## TL;DR

You describe the secret you need in a `SecretClaim`, and SecretFactory creates and maintains the Kubernetes `Secret`. No bootstrap Jobs, no hand-run scripts, and no secret values in Git.

- **Sources:** random bytes, passwords, templates, copies of other Secrets, OpenBao KV reads, and OAuth2/OIDC dynamic client registration.
- **Lifecycle:** create-once or continuous reconciliation, scheduled or manual rotation, and automatic refresh when a copy source changes.
- **Guardrails:** cross-namespace copies, OpenBao paths and registration providers are governed by operator-side policy that a claim author cannot widen.
- **Delivery:** ordinary Kubernetes Secrets, or files mounted through an optional Secrets Store CSI Driver provider.
- **Install:** `kubectl apply -k "github.com/quxyzzy/secret-factory?ref=${VERSION}"`, where `VERSION` is a release tag (see [Quick Start](#1-install-secretfactory)).
- **Status:** the API is `v1alpha1` and may change between releases.

## Overview

SecretFactory automates the creation and lifecycle management of cluster-internal secrets that don't require human intervention. It replaces bootstrap Jobs and imperative scripts with declarative `SecretClaim` resources.

Instead of embedding secret generation in application deployments or relying on manual steps, you declare your secret requirements once via a `SecretClaim`, and SecretFactory materializes the actual Kubernetes `Secret` objects. This enables:

- **Reproducible deployments**: Secrets are generated consistently across environments
- **Simplified operations**: No more bootstrap Jobs or manual secret rotation scripts
- **Auditable**: Full event tracking and status visibility for all secret operations
- **Flexible**: Support for generated values, templated configs, cross-secret copying, and external sources

## Key Features

- **Declarative secret generation** via `SecretClaim` CRD
- **Multiple generator types**: random tokens, passwords, templates, cross-secret copying, OpenBao KV, and OIDC dynamic client registration
- **Reusable generator definitions** via the `SecretClass` CRD
- **Idempotent by default**: `IfNotExists` mode prevents accidental secret rotation
- **Automatic rotation**: time-based (`maxAge`) or cron `schedule`, with manual trigger annotation
- **CSI delivery**: a Secrets Store CSI Driver provider, with `SecretBinding` allowlists keyed by SPIFFE-format workload IDs
- **Policy enforcement**: namespace allow and deny lists, plus server-side copy, OpenBao and registration policy
- **Full observability**: Kubernetes events, status conditions, and Prometheus metrics
- **Hardened defaults**: non-root containers, authenticated controller metrics, no secret values in logs, status or events

## Quick Start

### 1. Install SecretFactory

Pick a release. This selects the newest tag; you can instead set `VERSION` to any tag from the repository's tags page.

```bash
VERSION=$(git ls-remote --tags --refs --sort=-version:refname https://github.com/quxyzzy/secret-factory 'v*' | head -n1 | sed 's|.*/||')
```

**Option A: plain manifest (quickest)**

```bash
kubectl apply -f "https://raw.githubusercontent.com/quxyzzy/secret-factory/${VERSION}/deploy/install.yaml"
```

**Option B: kustomize (recommended for GitOps and overlay workflows)**

```bash
kubectl apply -k "github.com/quxyzzy/secret-factory?ref=${VERSION}"
```

Both options deploy the controller and the provider DaemonSet in the `secretfactory-system` namespace. The namespace is labelled for the `privileged` Pod Security level because the provider uses a `hostPath` volume for its CSI socket.

OpenBao and the Secrets Store CSI Driver are only needed for the features that use them.

> A Helm chart is not yet provided. Contributions welcome.

Verify the deployment is ready:

```bash
kubectl -n secretfactory-system get deployment secretfactory-controller-manager
kubectl -n secretfactory-system get pods
```

### 2. Create Your First Secret Claim

Create a simple `SecretClaim` to generate a random API token:

```yaml
apiVersion: secretfactory.io/v1alpha1
kind: SecretClaim
metadata:
  name: my-api-token
  namespace: default
spec:
  secretName: my-api-token-secret
  keys:
    - name: token
      generator:
        random:
          length: 64
          encoding: base64
```

Apply it:

```bash
kubectl apply -f my-api-token.yaml
```

### 3. Verify the Secret was Created

```bash
$ kubectl get secretclaim my-api-token
NAME           SECRET NAME           SECRET TYPE   READY   AGE
my-api-token   my-api-token-secret   Opaque        True    2s

$ kubectl get secret my-api-token-secret -o jsonpath='{.data.token}' | base64 -d
# Outputs your randomly generated 64-byte token
```

## Generator Types

SecretFactory provides six generators. Each key takes exactly one, either inline (`generator`) or through a `secretClass`.

`random`, `password` and `dcrClient` values are generated once and then kept until the claim rotates. `template`, `copy` and `bao` values are re-evaluated on each `Always` reconcile.

### Random Generator

Generates cryptographically random byte sequences with configurable encoding.

**Use cases**: API tokens, service credentials, TLS seed values, random IDs

**Configuration**:
- `length` (required): Number of bytes to generate (1–65536)
- `encoding` (optional, default `base64`): `raw`, `hex`, or `base64`

**Example**:

```yaml
keys:
  - name: api-token
    generator:
      random:
        length: 64
        encoding: base64
```

### Password Generator

Generates random passwords with character constraints.

**Use cases**: Database passwords, user accounts, service authentication credentials

**Configuration**:
- `length` (required): Number of characters (8–65536)
- `includeUppercase` (optional, default `true`): Add uppercase letters (A-Z)
- `includeLowercase` (optional, default `true`): Add lowercase letters (a-z)
- `includeNumbers` (optional, default `true`): Add digits (0-9)
- `includeSymbols` (optional, default `false`): Add special characters (!@#$%^&*)
- `excludeCharacters` (optional): Characters to exclude (e.g. visually ambiguous `O0Il1`)

**Example**:

```yaml
keys:
  - name: database-password
    generator:
      password:
        length: 32
        includeUppercase: true
        includeLowercase: true
        includeNumbers: true
        includeSymbols: true
        excludeCharacters: "O0Il1"
```

### Template Generator

Generates values by substituting placeholders with other keys from the same claim.

**Use cases**: Connection strings, configuration files, URLs with embedded credentials

**Configuration**:
- `template` (required, up to 16 KiB): Template string with `{{.keyName}}` or `{{ .keyName }}` placeholders

This is plain substitution, not Go `text/template`: conditionals, loops and functions are not supported, and referencing an unknown key is an error. Rendered output is capped at 1 MiB. Keys are resolved in dependency order automatically; circular references are rejected.

**Example**:

```yaml
keys:
  - name: username
    generator:
      password:
        length: 16
        includeSymbols: false
  - name: password
    generator:
      password:
        length: 32
        includeSymbols: true
  - name: connection-string
    generator:
      template:
        template: "postgres://{{.username}}:{{.password}}@db.example.com/myapp"
```

### Copy Generator

Copies a key value from another existing Kubernetes secret.

**Use cases**: Replicating credentials across namespaces, centralizing secret management

**Configuration**:
- `namespace` (required): Namespace containing the source secret
- `name` (required): Name of the source secret
- `key` (required): Key within the source secret to copy

**Security**: Copying within the claim's own namespace is always allowed. Copying from another namespace must be granted in the operator configuration (see [Operator Policy](#operator-policy)). A claim's `spec.policy.allowCopyFrom` can only narrow that grant, never widen it.

**Example**:

```yaml
spec:
  secretName: application-database-secret
  policy:
    allowCopyFrom:            # optional, narrows the operator policy
      - shared-secrets
  keys:
    - name: db-password
      generator:
        copy:
          namespace: shared-secrets
          name: database-credentials
          key: password
```

### Bao Generator

Reads one field from an OpenBao KV secret. The controller logs in with OpenBao's Kubernetes auth method, using a short-lived projected ServiceAccount token (audience `vault`).

**Configuration**:
- `path` (required): API path, for example `kv/data/myapp/config`. KV v2 responses are unwrapped automatically.
- `key` (required): Field name within that secret

```yaml
keys:
  - name: api-key
    generator:
      bao:
        path: kv/data/myapp/config
        key: api-key
```

Set `bao.address`, `bao.role` and, for a private CA, `bao.caCertPath` (with the CA bundle mounted into the pod) in the operator configuration.

### DCR Client Generator

Registers an OAuth2/OIDC client using Dynamic Client Registration (RFC 7591) and stores a JSON object containing `client_id` and `client_secret`.

**Configuration**:
- `provider` (required): Name of a provider defined in the operator configuration. Claims cannot supply a URL.
- `clientName` (required): Display name of the client
- `redirectURIs`, `grantTypes` (optional)

```yaml
keys:
  - name: oidc-client
    generator:
      dcrClient:
        provider: my-idp
        clientName: myapp
        redirectURIs:
          - https://myapp.example.com/callback
```

The provider's registration token is read from OpenBao, so this generator requires OpenBao. Rotating the claim registers a new client; old clients are not deleted at the provider.

## SecretClass

`SecretClass` is a namespaced, reusable generator definition. Instead of repeating the same generator config across multiple claims, define it once and reference it by name. A claim can only use a `SecretClass` from its own namespace.

```yaml
apiVersion: secretfactory.io/v1alpha1
kind: SecretClass
metadata:
  name: oauth2-client-secret
  namespace: default
spec:
  generator:
    random:
      length: 64
      encoding: base64
```

Reference it from a `SecretClaim`:

```yaml
apiVersion: secretfactory.io/v1alpha1
kind: SecretClaim
metadata:
  name: my-app-oauth
  namespace: default
spec:
  secretName: my-app-oauth-secret
  keys:
    - name: client-secret
      secretClass:
        name: oauth2-client-secret
```

`secretClass` and `generator` are mutually exclusive on a key.

## Operator Policy

Administrators control what claims may do through the `secretfactory-config` ConfigMap in `secretfactory-system`. Policy is keyed by the namespace of the claim. See `manifests/configmap.yaml` for the commented defaults.

```yaml
allowedNamespaces: []        # empty = every namespace that is not denied
deniedNamespaces: [kube-system, kube-public, kube-node-lease, secretfactory-system]
refreshInterval: 1h          # re-read interval for Always claims with bao or copy keys
policy:
  copy:                      # claim namespace -> extra source namespaces
    myapp: [shared-secrets]
  bao:
    defaultPathPrefix: "kv/data/{namespace}/"   # "" disables the default grant
    paths:                   # extra grants; a trailing "/" means prefix, otherwise exact
      myapp: [kv/data/common/smtp]
  dcr:
    providers:
      - name: my-idp
        url: https://auth.example.com           # must be https
        registrationPath: /application/o/register/
        tokenBaoPath: kv/data/sso/dcr
        tokenBaoKey: token
        allowedNamespaces: [myapp]              # empty = no namespace may use it
```

The controller reads this file at startup. Restart the controller and the provider after changing it.

By default, claims in a namespace may read `kv/data/<namespace>/` in OpenBao. The `auth/`, `sys/`, `identity/` and `cubbyhole/` paths are always refused. The OpenBao policy attached to the operator's role is the outer limit, so keep it as narrow as possible.

### Who can do what

- Permission to create a `SecretClaim` in a namespace lets its holder copy any Secret in that namespace into a new one, and read every OpenBao path that policy grants to the namespace. Grant it as you would grant permission to read Secrets.
- Permission to create a `SecretBinding` in a namespace is equivalent to permission to read every Secret in it (see [CSI Access Control](#spiffe-based-access-control)).
- The controller's ServiceAccount can read and write Secrets cluster-wide, and the provider's can read them cluster-wide. Treat `secretfactory-system` as a privileged namespace.

## Secret Lifecycle

### CreateMode

Controls how the controller behaves when the secret already exists:

- **`IfNotExists`** (default): Create the secret once and leave its data alone afterwards. A pre-existing Secret that SecretFactory does not manage is left untouched, and the claim reports `SecretExistsUnmanaged`.
- **`Always`**: Reconcile data and metadata whenever they drift. Existing `random`, `password` and `dcrClient` values are reused, so this mode is for self-healing, not rotation. Claims with `copy` or `bao` keys are refreshed every `refreshInterval`, and a change to a copy source triggers an immediate refresh.

SecretFactory never takes over a Secret that another owner controls or that it did not create. Such claims report `SecretNotOwned`.

```yaml
spec:
  secretName: managed-credentials
  policy:
    createMode: Always
```

### Immutability

```yaml
spec:
  secretName: immutable-token
  immutable: true
```

An immutable Secret cannot be updated, including by rotation. The claim stays ready and reports `Immutable`.

### Secret Metadata

Add labels and annotations to the generated Secret:

```yaml
spec:
  secretName: app-db-client
  secretMetadata:
    labels:
      cnpg.io/reload: "true"
```

Metadata is additive: removing an entry from the claim does not remove it from an existing Secret. The `secretfactory.io/` prefix is reserved.

The secret type (`spec.secretType`) cannot be changed after creation.

## Rotation

SecretFactory can automatically rotate secrets on a schedule or by age, and supports immediate manual rotation via annotation.

### Automatic Rotation

Configure `spec.rotation` with either a cron schedule or a maximum age (mutually exclusive):

```yaml
# Rotate monthly via cron
spec:
  rotation:
    schedule: "0 0 1 * *"

# Rotate every 90 days by age
spec:
  rotation:
    maxAge: "2160h"
```

### Manual Rotation

Trigger an immediate rotation at any time with:

```bash
kubectl annotate secretclaim <name> -n <ns> secretfactory.io/rotate=now --overwrite
```

The annotation is automatically cleared after the rotation completes.

If you add `spec.rotation` to a claim whose Secret already exists, the schedule is measured from the time the controller first sees the rotation spec. `maxAge` must be at least `1h`. The manual trigger also works on claims without `spec.rotation`.

### Rotation Status

Check rotation progress and history:

```bash
kubectl get secretclaim <name> -n <ns> -o jsonpath='{.status.rotation}'
```

Status fields:
- `lastRotation`: Timestamp of the last rotation
- `nextRotation`: When the next rotation is scheduled
- `rotationCount`: Total number of rotations performed

### Workload Restart

SecretFactory does not automatically restart workloads after rotation. Consumers must either:
- Watch mounted secret files for changes (recommended for CSI-mounted secrets — see [SPIFFE-Based Access Control](#spiffe-based-access-control))
- Be restarted manually: `kubectl rollout restart deployment/<name>`

## SPIFFE-Based Access Control

SecretFactory includes a [Secrets Store CSI Driver](https://secrets-store-csi-driver.sigs.k8s.io/) provider that mounts secrets as CSI volumes. A `SecretBinding` lists which workload identities, written as SPIFFE IDs, may mount a Secret, including pods in other namespaces.

**Security model:** the provider does not verify an SVID. It builds the ID `spiffe://<trust-domain>/ns/<namespace>/sa/<serviceaccount>` from the pod attributes that the CSI driver passes at mount time and compares it with the binding's allowlist. The trust therefore rests on the kubelet and the CSI driver. The ID format matches SPIRE's Kubernetes convention, but SPIRE is not required.

Because the provider can read any Secret, anyone who can create a `SecretBinding` in a namespace can expose any Secret in it to any pod. Restrict that permission accordingly.

**Benefits over syncing copies of a Secret:**
- Cross-namespace sharing is explicit, per identity and per key
- Consumers need no RBAC access to the source Secret and keep no copy of it
- Files are mounted on tmpfs

### Prerequisites

The Secrets Store CSI Driver must be installed in your cluster:

```bash
helm repo add secrets-store-csi-driver \
  https://kubernetes-sigs.github.io/secrets-store-csi-driver/charts

helm install csi-secrets-store \
  secrets-store-csi-driver/secrets-store-csi-driver \
  --namespace kube-system \
  --set syncSecret.enabled=false
```

To rotate mounted files, also enable the driver's rotation feature (`--set enableSecretRotation=true`).

### Step 1: Create the SecretClaim

Generate the secret as usual, in a namespace that holds shared secrets (`secretfactory-system` is denied by default). The walkthrough uses `shared-secrets` for the secret and `myapp` for the workload:

```bash
kubectl create namespace shared-secrets
kubectl create namespace myapp
kubectl create serviceaccount myapp -n myapp
```

```yaml
apiVersion: secretfactory.io/v1alpha1
kind: SecretClaim
metadata:
  name: myapp-db-password
  namespace: shared-secrets
spec:
  secretName: myapp-db-password
  keys:
    - name: password
      generator:
        password:
          length: 32
          includeSymbols: true
```

### Step 2: Create a SecretBinding

`SecretBinding` defines which SPIFFE identities are allowed to access the secret:

```yaml
apiVersion: secretfactory.io/v1alpha1
kind: SecretBinding
metadata:
  name: myapp-db-password-binding
  namespace: shared-secrets
spec:
  secretRef:
    name: myapp-db-password
    keys:           # optional — omit to expose all keys
      - password
  accessPolicy:
    allowedSPIFFEIDs:
      - spiffe://your.trust.domain/ns/myapp/sa/myapp
```

### Step 3: Create a SecretProviderClass

In the application namespace, create a `SecretProviderClass` referencing the binding:

```yaml
apiVersion: secrets-store.csi.x-k8s.io/v1
kind: SecretProviderClass
metadata:
  name: myapp-db-password
  namespace: myapp
spec:
  provider: secretfactory
  parameters:
    secretBinding: shared-secrets/myapp-db-password-binding
```

### Step 4: Mount in a Pod

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: myapp
  namespace: myapp
spec:
  serviceAccountName: myapp
  containers:
  - name: myapp
    image: myapp:latest
    volumeMounts:
    - name: secrets
      mountPath: /secrets
      readOnly: true
  volumes:
  - name: secrets
    csi:
      driver: secrets-store.csi.k8s.io
      readOnly: true
      volumeAttributes:
        secretProviderClass: myapp-db-password
```

The secret is available at `/secrets/password`. The CSI driver mounts it as tmpfs — it is kept in RAM only and cleared on pod termination.

### How Mount Authorization Works

```mermaid
sequenceDiagram
    participant Pod as Application Pod
    participant CSI as CSI Driver
    participant Prov as Provider (DaemonSet)
    participant K8s as Kubernetes API

    Pod->>CSI: Mount volume (SecretProviderClass)
    CSI->>Prov: NodePublishVolume(namespace, serviceAccount)
    Prov->>K8s: Get SecretBinding
    K8s-->>Prov: SecretBinding (allowedSPIFFEIDs)
    Prov->>Prov: Construct SPIFFE ID\nspiffe://trust-domain/ns/.../sa/...
    alt SPIFFE ID in allowedSPIFFEIDs
        Prov->>K8s: Get Secret
        K8s-->>Prov: Secret data
        Prov-->>CSI: File contents
        CSI-->>Pod: tmpfs mount at /secrets/
    else SPIFFE ID not authorized
        Prov-->>CSI: Access denied
        CSI-->>Pod: Volume mount fails
    end
```

The provider receives the pod's namespace and ServiceAccount name from the CSI driver at mount time and constructs the SPIFFE ID as:

```
spiffe://<trust-domain>/ns/<pod-namespace>/sa/<service-account>
```

This is validated against `SecretBinding.spec.accessPolicy.allowedSPIFFEIDs`. Pods whose identity is not in the allowlist receive an access-denied error and the volume mount fails.

The trust domain is configured via `--trust-domain` on the provider DaemonSet. The manifests default to `cluster.local`. If you are using Cilium with SPIRE, change this to `spiffe.cilium` (or whatever trust domain your SPIRE server is configured with).

### Rotation and CSI Mounts

With secret rotation enabled in the CSI driver, the driver polls the provider and updates mounted files after a Secret changes. Applications that re-read those files pick up new values without a restart.

### Live-from-OpenBao Mounts

The provider can also read from OpenBao at mount time, so the value is never stored in a Kubernetes Secret. It logs in with the pod's own ServiceAccount token, which requires the CSI driver to request tokens with audience `vault` (`tokenRequests`).

Map each pod namespace to an OpenBao role in the operator configuration. The path must also be allowed by `policy.bao` for that namespace. Unmapped namespaces are refused.

```yaml
provider:
  baoRoles:
    myapp: myapp-reader
```

```yaml
apiVersion: secrets-store.csi.x-k8s.io/v1
kind: SecretProviderClass
metadata:
  name: myapp-api-key
  namespace: myapp
spec:
  provider: secretfactory
  parameters:
    baoPath: kv/data/myapp/config
    baoKey: api-key
    outputFile: api-key       # optional, defaults to baoKey
```

## Status and Conditions

Each `SecretClaim` has a `Ready` condition:

```bash
kubectl describe secretclaim my-secret
kubectl get secretclaim my-secret -o jsonpath='{.status.conditions[0]}'
```

**Ready=True reasons**:
- `SecretCreated`, `SecretUpdated`, `SecretRotated`: The Secret was written
- `SecretExists`: The Secret already exists in `IfNotExists` mode
- `SecretExistsUnmanaged`: An unmanaged Secret exists and was left untouched
- `SecretUpToDate`: `Always` mode, nothing to change
- `Immutable`: The Secret is immutable

**Ready=False reasons**:
- `NamespaceNotAllowed`: The claim's namespace is denied by operator policy
- `PolicyDenied`: A copy source, OpenBao path or registration provider is not allowed
- `SecretNotOwned`: The target Secret belongs to something else
- `TypeChangeUnsupported`, `RotationInvalid`, `InvalidSpec`, `TemplateError`: Fix the claim
- `CopySourceUnavailable`, `BaoReadFailed`, `DcrFailed`, `SecretClassUnavailable`: A dependency is missing or failing; retried
- `GenerationFailed`, `SecretFetchFailed`, `OwnerReferenceFailed`, `CreationFailed`, `UpdateFailed`: See the controller logs

Status messages and events are deliberately brief. Details are written to the controller log.

## Observability

### Kubernetes Events

```bash
kubectl describe secretclaim my-secret
kubectl get events -n default --sort-by='.lastTimestamp'
```

An event is recorded whenever the `Ready` reason changes, using the reasons listed above.

### Prometheus Metrics

The controller serves metrics on port `8080` (`/metrics`) over HTTPS with a self-signed certificate. Scrapers must present a ServiceAccount token that is bound to the `secretfactory-metrics-reader` ClusterRole. Setting `metricsSecure: false` serves plain HTTP without authentication.

The provider serves its metrics on loopback only (`127.0.0.1:8080`), so they cannot be scraped from outside the pod.

| Metric | Type | Description |
|--------|------|-------------|
| `secretfactory_secrets_total{status="created"}` | Counter | Newly created secrets |
| `secretfactory_secrets_total{status="updated"}` | Counter | Updated secrets (Always mode or rotation) |
| `secretfactory_secrets_total{status="skipped"}` | Counter | Skipped (already exists, no change) |
| `secretfactory_secrets_total{status="error"}` | Counter | Failed operations |
| `secretfactory_generator_errors_total{type="..."}` | Counter | Errors per generator type |
| `secretfactory_reconcile_duration_seconds` | Histogram | Reconciliation latency |
| `secretfactory_rotation_total` | Counter | Rotations, by claim and namespace |
| `secretfactory_rotation_failures_total` | Counter | Rotation failures, by claim, namespace and reason |

**Useful queries**:

```promql
# Error rate
rate(secretfactory_secrets_total{status="error"}[5m])

# P95 reconciliation latency
histogram_quantile(0.95, rate(secretfactory_reconcile_duration_seconds_bucket[5m]))

# Operations breakdown
rate(secretfactory_secrets_total[1m])
```

To check the metrics by hand, grant a ServiceAccount the reader role, then port-forward:

```bash
kubectl create serviceaccount metrics-test -n secretfactory-system
kubectl create clusterrolebinding secretfactory-metrics-test \
  --clusterrole=secretfactory-metrics-reader \
  --serviceaccount=secretfactory-system:metrics-test

kubectl -n secretfactory-system port-forward \
  deployment/secretfactory-controller-manager 8080:8080

# in another terminal
curl -k -H "Authorization: Bearer $(kubectl create token metrics-test -n secretfactory-system)" \
  https://localhost:8080/metrics | grep secretfactory_
```

### ServiceMonitor (Prometheus Operator)

```yaml
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: secretfactory
  namespace: secretfactory-system
spec:
  selector:
    matchLabels:
      app.kubernetes.io/name: secretfactory
  endpoints:
    - port: metrics
      interval: 30s
      scheme: https
      bearerTokenFile: /var/run/secrets/kubernetes.io/serviceaccount/token
      tlsConfig:
        insecureSkipVerify: true
```

Bind your Prometheus ServiceAccount to the `secretfactory-metrics-reader` ClusterRole.

### Alert Rules

A ready-to-apply `PrometheusRule` manifest is provided in `examples/prometheus-rules.yaml`. It includes four alerts:

| Alert | Condition | Severity |
|-------|-----------|----------|
| `SecretFactoryReconcileFailures` | Error rate >0.1/sec for 10m | warning |
| `SecretFactoryHighLatency` | P95 reconcile duration >5s for 15m | warning |
| `SecretFactoryControllerDown` | 0 available replicas for 2m (needs kube-state-metrics) | critical |
| `SecretFactoryGeneratorErrors` | Any generator errors | warning |

```bash
kubectl apply -f examples/prometheus-rules.yaml
```

The provider logs each denied mount with `"event": "security"`, so alert on denials from your log system.

## Troubleshooting

### Secret not created

Check the claim status first:

```bash
kubectl describe secretclaim my-secret
```

Common issues:

1. **Rejected by the API server**: each key needs exactly one of `generator` or `secretClass`, and a generator needs exactly one type.
2. **`TemplateError`**: check for unknown key references, unsupported template syntax, or a dependency cycle.
3. **`NamespaceNotAllowed`**: check `allowedNamespaces` and `deniedNamespaces` in the `secretfactory-config` ConfigMap.

### Copy generator fails

**`PolicyDenied`**: grant the source namespace under `policy.copy.<claim namespace>` in the operator configuration and restart the controller. If the claim sets `allowCopyFrom`, it must list the namespace too.

**`CopySourceUnavailable`**: check that the source Secret and key exist and the value is not empty:

```bash
kubectl get secret <name> -n <source-namespace>
```

### Password constraints too restrictive

**`at least one character set must be included`**: At least one of `includeUppercase`, `includeLowercase`, `includeNumbers`, or `includeSymbols` must be true. Also verify `excludeCharacters` isn't eliminating all remaining characters.

### Secret already exists (created outside SecretFactory)

- `IfNotExists` mode: the claim reports `SecretExistsUnmanaged` and the Secret is left as it is.
- `Always` mode: the claim reports `SecretNotOwned`. Delete the existing Secret to let SecretFactory create it.

### CSI mount denied

**`PermissionDenied`**: the pod's identity is not in `SecretBinding.spec.accessPolicy.allowedSPIFFEIDs`. Check the constructed SPIFFE ID matches what you specified:

```bash
# Expected format: spiffe://<trust-domain>/ns/<namespace>/sa/<serviceaccount>
kubectl get pod <pod> -o jsonpath='{.spec.serviceAccountName}'
kubectl get secretbinding <name> -n <binding-namespace> -o yaml
```

### SecretBinding not found

```bash
kubectl get secretbinding -A
kubectl -n secretfactory-system logs -l app.kubernetes.io/name=secretfactory-provider
```

## Examples

The `examples/` directory contains ready-to-run manifests:

| File | Description |
|------|-------------|
| `random-example.yaml` | Generate a 64-byte base64-encoded token |
| `password-example.yaml` | Generate a complex password |
| `template-example.yaml` | Username, password, and connection string |
| `copy-example.yaml` | Copy a key from another secret |
| `secretclass-example.yaml` | Reusable generator template |
| `secretbinding-example.yaml` | Full SPIFFE-based access control flow |
| `secretbinding-claim-example.yaml` | SecretClaim for use with SecretBinding |
| `secretbinding-clusterspiffeid-example.yaml` | ClusterSPIFFEID for workload identity |
| `secretbinding-secretproviderclass-example.yaml` | SecretProviderClass for CSI mounting |
| `prometheus-rules.yaml` | PrometheusRule alert rules |

Try the basic examples:

```bash
kubectl apply -f examples/random-example.yaml
kubectl get secretclaim -w
kubectl get secret api-token-secret -o yaml
```

## Architecture

```mermaid
flowchart TB
    subgraph you["You define"]
        sc["SecretClaim\n(what to generate)"]
        sb["SecretBinding\n(who can access)"]
        spc["SecretProviderClass\n(how to mount)"]
    end

    subgraph sf["secretfactory-system"]
        ctrl["Controller\n(Deployment)"]
        prov["Provider\n(DaemonSet)"]
    end

    secret[("Kubernetes Secret")]

    csi["Secrets Store CSI Driver"]
    pod["Application Pod"]

    sc -->|reconcile| ctrl
    ctrl -->|create / update| secret

    pod -->|volume mount| csi
    csi -->|gRPC| prov
    spc -->|binding ref| prov
    sb -->|SPIFFE allowlist| prov
    prov -->|fetch + verify| secret
    prov -->|file contents| csi
    csi -->|tmpfs at /secrets/| pod
```

SecretFactory is a Kubernetes operator built with controller-runtime and kubebuilder. It consists of two components:

**Controller** (Deployment): Watches `SecretClaim` resources and:
1. Validates the claim configuration
2. Generates secret data using pluggable generators
3. Creates or updates standard Kubernetes `Secret` objects
4. Enforces operator policy (namespaces, copy sources, OpenBao paths, registration providers)
5. Reports status via conditions and events
6. Emits metrics for observability

**Provider** (DaemonSet): Implements the Secrets Store CSI Driver provider interface. Runs on every node and handles CSI volume mount requests by:
1. Parsing the `SecretBinding` reference from the `SecretProviderClass`
2. Constructing the pod's SPIFFE ID from CSI request attributes
3. Validating the SPIFFE ID against the binding's access policy
4. Fetching the secret from the Kubernetes API
5. Returning secret data as files for tmpfs mounting

Generated secrets carry the label `secretfactory.io/managed=true` and are owned by their `SecretClaim` — deleting the claim also deletes the secret.

### Deployment

Both components run in `secretfactory-system` with:
- Non-root user, read-only root filesystem, all capabilities dropped. The provider has one root init container, limited to `CHOWN` and `FOWNER`, that prepares its socket directory
- Digest-pinned build and base images
- Controller RBAC: read and write Secrets, read SecretFactory resources, emit events, and review tokens for metrics authentication. Provider RBAC: read Secrets and SecretBindings
- Liveness and readiness probes on port 8081
- Controller metrics on port 8080 (HTTPS, authenticated)
- Default resource limits: controller 500m CPU / 512Mi, provider 200m / 128Mi

## License

Apache 2.0 — see [LICENSE](LICENSE).
