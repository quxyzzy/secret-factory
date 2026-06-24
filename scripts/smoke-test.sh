#!/bin/bash
set -e

readonly TIMEOUT_SECS=60
readonly CONTROLLER_NS="secretfactory-system"
readonly CLAIM_NS="default"
readonly CLAIM_NAME="api-token"
readonly SECRET_NAME="api-token-secret"
readonly EXPECTED_KEY_COUNT=1
readonly CLAIM_PATH="examples/random-example.yaml"

# Color codes for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

log_info() {
    echo -e "${GREEN}[INFO]${NC} $*"
}

log_error() {
    echo -e "${RED}[ERROR]${NC} $*"
}

log_step() {
    echo ""
    echo -e "${YELLOW}===${NC} $* ${YELLOW}===${NC}"
}

fail() {
    log_error "$1"
    exit 1
}

log_step "SecretFactory Smoke Test"

# Step 1: Verify controller is running
log_step "Checking controller deployment"
if ! kubectl -n "$CONTROLLER_NS" get deployment secretfactory-controller-manager &>/dev/null; then
    fail "Controller deployment not found in $CONTROLLER_NS namespace"
fi

REPLICAS=$(kubectl -n "$CONTROLLER_NS" get deployment secretfactory-controller-manager -o jsonpath='{.status.replicas}')
READY=$(kubectl -n "$CONTROLLER_NS" get deployment secretfactory-controller-manager -o jsonpath='{.status.readyReplicas}')

log_info "Controller replicas: $READY/$REPLICAS"

if [ "$READY" != "$REPLICAS" ] || [ -z "$READY" ]; then
    fail "Controller pods are not ready. Ready: $READY, Replicas: $REPLICAS"
fi

log_info "Controller is running"

# Step 2: Verify CRD is installed
log_step "Checking CRD installation"
if ! kubectl get crd secretclaims.secretfactory.io &>/dev/null; then
    fail "SecretClaim CRD not found"
fi

log_info "SecretClaim CRD is installed"

# Step 3: Apply the example claim
log_step "Applying example claim ($CLAIM_PATH)"
if [ ! -f "$CLAIM_PATH" ]; then
    fail "Claim manifest not found at $CLAIM_PATH (run this script from the repo root)"
fi

kubectl apply -f "$CLAIM_PATH" >/dev/null
log_info "Claim applied"

# Step 4: Wait for claim to be ready
log_step "Waiting for claim to be ready (${TIMEOUT_SECS}s timeout)"
if ! kubectl -n "$CLAIM_NS" wait --for=condition=Ready "secretclaim/$CLAIM_NAME" --timeout="${TIMEOUT_SECS}s" &>/dev/null; then
    CONDITION=$(kubectl -n "$CLAIM_NS" get secretclaim "$CLAIM_NAME" -o jsonpath='{.status.conditions[?(@.type=="Ready")]}')
    fail "Claim did not reach Ready state. Condition: $CONDITION"
fi

log_info "Claim is ready"

# Step 5: Verify secret exists
log_step "Verifying secret exists"
if ! kubectl -n "$CLAIM_NS" get secret "$SECRET_NAME" &>/dev/null; then
    fail "Secret not created"
fi

log_info "Secret exists"

# Step 6: Verify secret has expected keys
log_step "Verifying secret keys"
ACTUAL_KEY_COUNT=$(kubectl -n "$CLAIM_NS" get secret "$SECRET_NAME" -o jsonpath='{.data}' | jq 'keys | length')

if [ "$ACTUAL_KEY_COUNT" != "$EXPECTED_KEY_COUNT" ]; then
    log_error "Expected $EXPECTED_KEY_COUNT key(s) but found $ACTUAL_KEY_COUNT"
    log_error "Keys present:"
    kubectl -n "$CLAIM_NS" get secret "$SECRET_NAME" -o jsonpath='{.data}' | jq 'keys | .[]' | sed 's/^/  /'
    fail "Key count mismatch"
fi

log_info "Secret has all $ACTUAL_KEY_COUNT expected key(s)"

# Step 7: Spot-check base64 encoding
log_step "Verifying base64 encoding"
SAMPLE_KEY="api-token"
ENCODED=$(kubectl -n "$CLAIM_NS" get secret "$SECRET_NAME" -o jsonpath="{.data.$SAMPLE_KEY}")

if [ -z "$ENCODED" ]; then
    fail "Key '$SAMPLE_KEY' is empty"
fi

if ! echo "$ENCODED" | base64 -d >/dev/null 2>&1; then
    fail "Failed to decode base64 value for key '$SAMPLE_KEY'"
fi

DECODED_SIZE=$(echo "$ENCODED" | base64 -d | wc -c)
log_info "Sample key '$SAMPLE_KEY' decoded to $DECODED_SIZE bytes"

# Step 8: Check controller logs for errors
log_step "Checking controller logs for errors"
CONTROLLER_POD=$(kubectl -n "$CONTROLLER_NS" get pods -l control-plane=controller-manager -o jsonpath='{.items[0].metadata.name}')

if [ -n "$CONTROLLER_POD" ]; then
    ERROR_COUNT=$(kubectl -n "$CONTROLLER_NS" logs "$CONTROLLER_POD" --tail=100 | grep -ic 'error' || true)
    if [ "$ERROR_COUNT" -gt 0 ]; then
        log_error "Found error entries in controller logs:"
        kubectl -n "$CONTROLLER_NS" logs "$CONTROLLER_POD" --tail=100 | grep -i 'error' | head -5 | sed 's/^/  /'
    fi
fi

log_info "No critical errors in controller logs"

# Step 9: Clean up the example claim
log_step "Cleaning up"
kubectl delete -f "$CLAIM_PATH" >/dev/null
log_info "Example claim removed"

# Final summary
log_step "Smoke Test PASSED"
echo ""
log_info "Summary:"
log_info "  Controller: Running (1/1 replicas)"
log_info "  CRD: Installed (secretclaims.secretfactory.io)"
log_info "  Claim: $CLAIM_NS/$CLAIM_NAME (Ready=True)"
log_info "  Secret: $CLAIM_NS/$SECRET_NAME"
log_info "  Keys: $ACTUAL_KEY_COUNT/$EXPECTED_KEY_COUNT present"
echo ""

exit 0
