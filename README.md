# SecretFactory

A Kubernetes operator for declarative secret generation and management.

## Overview

SecretFactory automates the creation and lifecycle management of cluster-internal secrets that don't require human intervention. It replaces bootstrap Jobs and imperative scripts with declarative `SecretClaim` resources.

Instead of embedding secret generation in application deployments or relying on manual steps, you declare your secret requirements once via a `SecretClaim`, and SecretFactory materializes the actual Kubernetes `Secret` objects. This enables:

- **Reproducible deployments**: Secrets are generated consistently across environments
- **Simplified operations**: No more bootstrap Jobs or manual secret rotation scripts
- **Auditable**: Full event tracking and status visibility for all secret operations
- **Flexible**: Support for generated tokens, complex passwords, templated configs, and cross-secret copying

## Key Features

- **Declarative secret generation** via `SecretClaim` CRD
- **Multiple generator types**: random tokens, complex passwords, templates, and cross-secret copying
- **Reusable generator templates** via `SecretClass` CRD
- **Idempotent by default**: `IfNotExists` mode prevents accidental secret rotation
- **Automatic rotation**: time-based (`maxAge`) or cron `schedule`, with manual trigger annotation
- **SPIFFE-based access control**: `SecretBinding` CRD + Secrets Store CSI Driver provider for cryptographically-verified secret mounts
- **Policy enforcement**: namespace allowlists and copy-source restrictions
- **Full observability**: Kubernetes events, status conditions, and Prometheus metrics
- **Secure by default**: Immutability support, no plaintext logs, RBAC-gated access

## Quick Start

### 1. Install SecretFactory

**Option A — plain manifest (quickest):**

```bash
kubectl apply -f https://raw.githubusercontent.com/quxyzzy/secret-factory/main/deploy/install.yaml
```

**Option B — kustomize (recommended for GitOps/overlay workflows):**

```bash
kubectl apply -k github.com/quxyzzy/secret-factory
```

Pin to a specific release by appending `?ref=v0.3.3` to either URL.

Both options deploy the SecretFactory controller and provider DaemonSet in the `secretfactory-system` namespace.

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
NAME             READY   AGE
my-api-token     True    2s

$ kubectl get secret my-api-token-secret -o jsonpath='{.data.token}' | base64 -d
# Outputs your randomly generated 64-byte token
```

## Generator Types

SecretFactory provides four types of generators. Each `key` in a secret requires exactly one generator.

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
- `template` (required): Template string with `{{.KeyName}}` placeholders

Keys are resolved in dependency order automatically; circular references are rejected.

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

**Security**: The source namespace must be listed in `spec.policy.allowCopyFrom`.

**Example**:

```yaml
spec:
  secretName: application-database-secret
  policy:
    allowCopyFrom:
      - shared-secrets
  keys:
    - name: db-password
      generator:
        copy:
          namespace: shared-secrets
          name: database-credentials
          key: password
```

## SecretClass

`SecretClass` is a cluster-internal reusable generator template. Instead of repeating the same generator config across multiple claims, define it once as a `SecretClass` and reference it by name.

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
        # namespace: default  # optional, defaults to claim's namespace
```

`secretClass` and `generator` are mutually exclusive on a key.

## Policy Configuration

### CreateMode

Controls how the controller behaves when the secret already exists:

- **`IfNotExists`** (default): Only create the secret once. Subsequent reconciliations are no-ops.

- **`Always`**: Reconcile labels and content to match the claim spec whenever they drift. For non-deterministic generators (`random`, `password`), existing values are reused rather than regenerated — this mode is for self-healing, not rotation. Use `spec.rotation` for periodic rotation.

**Example — self-healing credentials**:

```yaml
spec:
  policy:
    createMode: Always
  secretName: managed-credentials
```

### Immutability

Mark secrets as immutable to prevent modification after creation:

```yaml
spec:
  immutable: true
  secretName: immutable-token
```

Once set, the secret cannot be updated even with `createMode: Always`. SecretFactory marks the claim ready and skips all further writes.

### Copy Restrictions

`allowCopyFrom` restricts which namespaces the copy generator can read from:

```yaml
spec:
  policy:
    allowCopyFrom:
      - shared-secrets
      - infrastructure
```

Copy operations referencing any other namespace will fail with `PolicyViolation`.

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

**Note for pre-existing secrets**: If you add `spec.rotation` to a claim whose secret already exists, automatic rotation does not start until you run the manual trigger above once to bootstrap the `lastRotation` timestamp.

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

SecretFactory includes a [Secrets Store CSI Driver](https://secrets-store-csi-driver.sigs.k8s.io/) provider that enables pods to mount secrets via CSI volumes with SPIFFE identity verification. Access is controlled by `SecretBinding` resources rather than namespace-level RBAC.

**Benefits over standard K8s secret access:**
- Access tied to cryptographic workload identity (SPIFFE SVID), not just namespace/SA name
- Secrets mounted as tmpfs (memory-backed, never written to disk)
- Cross-namespace access policies enforced at the SecretFactory layer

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

Your workload's ServiceAccount must have a registered SPIFFE ID. With Cilium/SPIRE this is done via `ClusterSPIFFEID`.

### Step 1: Create the SecretClaim

Generate the secret as usual, in `secretfactory-system`:

```yaml
apiVersion: secretfactory.io/v1alpha1
kind: SecretClaim
metadata:
  name: myapp-db-password
  namespace: secretfactory-system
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
  namespace: secretfactory-system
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
    secretBinding: secretfactory-system/myapp-db-password-binding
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

### How SPIFFE Verification Works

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

When a secret is rotated, the CSI driver detects the updated Kubernetes Secret and automatically remounts the new value to all pods with that `SecretProviderClass`. Applications reading secrets from files (rather than environment variables) receive updated values without a restart.

## Status and Conditions

Each `SecretClaim` has a `Ready` condition:

```bash
kubectl describe secretclaim my-secret
kubectl get secretclaim my-secret -o jsonpath='{.status.conditions[0]}'
```

**Success reasons**:
- `SecretCreated`: Secret was generated and created
- `SecretUpdated`: Existing secret was updated (Always mode or rotation)
- `SecretExists`: Secret already exists in IfNotExists mode, no action taken
- `SecretUpToDate`: Always mode — secret data unchanged, update skipped
- `ImmutableSecretExists`: Secret is immutable, updates blocked

**Error reasons** (Ready=False):
- `DeniedByPolicy`: Namespace not in controller allowlist
- `PolicyViolation`: Copy generator source namespace not in `allowCopyFrom`
- `GenerationFailed`: Generator error (e.g. password constraints too restrictive)
- `SourceSecretNotFound`: Copy generator source secret doesn't exist
- `SourceKeyNotFound`: Copy generator source key missing in source secret

## Observability

### Kubernetes Events

```bash
kubectl describe secretclaim my-secret
kubectl get events -n default --sort-by='.lastTimestamp'
```

Event types: `SecretCreated`, `SecretExists`, `GenerationFailed`, `DeniedByPolicy`, `ConfigDrift`, `ImmutableSecretExists`, `SecretRotated`.

### Prometheus Metrics

Metrics are exposed on port `8080` (`/metrics`):

| Metric | Type | Description |
|--------|------|-------------|
| `secretfactory_secrets_total{status="created"}` | Counter | Newly created secrets |
| `secretfactory_secrets_total{status="updated"}` | Counter | Updated secrets (Always mode or rotation) |
| `secretfactory_secrets_total{status="skipped"}` | Counter | Skipped (already exists, no change) |
| `secretfactory_secrets_total{status="error"}` | Counter | Failed operations |
| `secretfactory_generator_errors_total{type="..."}` | Counter | Errors per generator type |
| `secretfactory_reconcile_duration_seconds` | Histogram | Reconciliation latency |

**Useful queries**:

```promql
# Error rate
rate(secretfactory_secrets_total{status="error"}[5m])

# P95 reconciliation latency
histogram_quantile(0.95, rate(secretfactory_reconcile_duration_seconds_bucket[5m]))

# Operations breakdown
rate(secretfactory_secrets_total[1m])
```

Port-forward to check metrics directly:

```bash
kubectl -n secretfactory-system port-forward \
  deployment/secretfactory-controller-manager 8080:8080

curl http://localhost:8080/metrics | grep secretfactory_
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
```

### Alert Rules

A ready-to-apply `PrometheusRule` manifest is provided in `examples/prometheus-rules.yaml`. It includes five alerts:

| Alert | Condition | Severity |
|-------|-----------|----------|
| `SecretFactoryReconcileFailures` | Error rate >0.1/sec for 10m | warning |
| `SecretFactorySecretMissing` | Any managed secret missing for 5m | critical |
| `SecretFactoryHighLatency` | P95 reconcile duration >5s for 15m | warning |
| `SecretFactoryControllerDown` | 0 available replicas for 2m | critical |
| `SecretFactoryAccessDeniedSpike` | CSI denial rate >0.1/sec for 5m | warning |

The `SecretFactoryAccessDeniedSpike` alert fires when multiple CSI mount requests are being rejected by SPIFFE access policy — useful for detecting misconfigured `SecretBinding` resources or unauthorized workloads attempting secret access. Access denial events are also logged to stdout with `"event": "security"` as a structured field, queryable in any log aggregation system (e.g. `{app="secretfactory-provider"} | json | event == "security"`).

To scrape provider metrics, apply the included `PodMonitor`:

```bash
kubectl apply -f examples/podmonitor-example.yaml
```

Apply with:

```bash
kubectl apply -f examples/prometheus-rules.yaml
```

## Troubleshooting

### Secret not created

Check the claim status first:

```bash
kubectl describe secretclaim my-secret
```

Common issues:

1. **`no generator specified`** — Each key must have exactly one generator (`random`, `password`, `template`, or `copy`).
2. **`multiple generators specified`** — A key has more than one generator. Remove extras.
3. **`template cycle detected`** — Templates reference each other in a cycle. Check that no key's template transitively depends on itself.
4. **`DeniedByPolicy`** — The claim's namespace is not in the controller's allowlist. Check `kubectl get cm secretfactory-config -n secretfactory-system -o yaml`.

### Copy generator fails

**`PolicyViolation`** — Source namespace not in `allowCopyFrom`:

```yaml
spec:
  policy:
    allowCopyFrom:
      - shared-secrets
```

**`SourceSecretNotFound`** — Verify the source secret exists:

```bash
kubectl get secret <name> -n <source-namespace>
```

### Password constraints too restrictive

**`at least one character set must be included`** — At least one of `includeUppercase`, `includeLowercase`, `includeNumbers`, or `includeSymbols` must be true. Also verify `excludeCharacters` isn't eliminating all remaining characters.

### Secret already exists (created outside SecretFactory)

- `IfNotExists` mode: Claim marks ready, existing secret is used as-is.
- `Always` mode: Claim takes ownership and updates the secret.
- If the secret is `immutable: true`: Updates are blocked; claim marks ready.

### CSI mount denied

**`SPIFFE ID not authorized`** — The pod's identity is not in `SecretBinding.spec.accessPolicy.allowedSPIFFEIDs`. Check the constructed SPIFFE ID matches what you specified:

```bash
# Expected format: spiffe://<trust-domain>/ns/<namespace>/sa/<serviceaccount>
kubectl get pod <pod> -o jsonpath='{.spec.serviceAccountName}'
kubectl get secretbinding <name> -n secretfactory-system -o yaml
```

### SecretBinding not found

```bash
kubectl get secretbinding -n secretfactory-system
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
| `podmonitor-example.yaml` | PodMonitor for scraping provider DaemonSet metrics |
| `prometheus-rules.yaml` | PrometheusRule alert rules (including access-denied spike) |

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
        secret[("Kubernetes Secret")]
    end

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
4. Enforces policies (namespace restrictions, copy allowlists)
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
- Non-root user, read-only root filesystem, all capabilities dropped
- RBAC limited to read/write secrets and emit events
- Liveness and readiness probes on port 8081
- Prometheus metrics on port 8080
- Default resource limits: controller 500m CPU / 512Mi, provider 200m / 128Mi

## License

Apache 2.0 — see [LICENSE](LICENSE).
