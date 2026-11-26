package generator

import "errors"

// ErrPolicyDenied is returned (wrapped) when operator policy denies a
// generator's requested access (Bao path, copy source, DCR provider).
var ErrPolicyDenied = errors.New("denied by policy")

// ErrSourceUnavailable is returned (wrapped) when a copy generator's source
// secret or key cannot be read (not found, missing key, empty value, or a
// transient API error). The wrapped message may include source names/paths
// for operator logs; callers map it to a coarse status reason (D6).
var ErrSourceUnavailable = errors.New("copy source unavailable")
