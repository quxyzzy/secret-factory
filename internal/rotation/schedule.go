package rotation

import (
	"fmt"
	"time"

	"github.com/robfig/cron/v3"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

// minRotationInterval is the smallest gap allowed between rotations, guarding against
// misconfigured schedules/maxAges that would rotate secrets in a tight loop (A-M2/S-H5).
const minRotationInterval = time.Hour

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// Validate checks that a RotationSpec won't rotate more often than minRotationInterval.
func Validate(spec *secretfactoryv1alpha1.RotationSpec) error {
	if spec == nil {
		return nil
	}

	if spec.Schedule != "" {
		sched, err := cronParser.Parse(spec.Schedule)
		if err != nil {
			return fmt.Errorf("invalid cron schedule %q: %w", spec.Schedule, err)
		}
		now := time.Now()
		first := sched.Next(now)
		second := sched.Next(first)
		if second.Sub(first) < minRotationInterval {
			return fmt.Errorf("cron schedule %q rotates more often than %s", spec.Schedule, minRotationInterval)
		}
		return nil
	}

	if spec.MaxAge != "" {
		d, err := time.ParseDuration(spec.MaxAge)
		if err != nil {
			return fmt.Errorf("invalid maxAge duration %q: %w", spec.MaxAge, err)
		}
		if d < minRotationInterval {
			return fmt.Errorf("maxAge %q must be at least %s", spec.MaxAge, minRotationInterval)
		}
	}

	return nil
}

// NeedsStamp reports whether a claim's rotation status has never recorded a rotation.
// The controller should stamp LastRotation=now on the existing secret in this case,
// rather than leaving it unset forever (which previously meant "never rotates" - A-M2).
func NeedsStamp(status *secretfactoryv1alpha1.RotationStatus) bool {
	return status == nil || status.LastRotation == nil
}

// IsRotationDue checks if a secret rotation is due based on the rotation spec and status.
// Returns (isDue, nextRotationTime). nextRotationTime is zero if no rotation is configured.
func IsRotationDue(spec *secretfactoryv1alpha1.RotationSpec, status *secretfactoryv1alpha1.RotationStatus) (bool, time.Time) {
	if spec == nil {
		return false, time.Time{}
	}

	now := time.Now()

	// Never rotated: not due yet, but surface when the first rotation would land
	// so the controller can requeue instead of never rotating (A-M2).
	if status == nil || status.LastRotation == nil {
		next, err := NextRotationTime(spec, now)
		if err != nil {
			return false, time.Time{}
		}
		return false, next
	}

	lastRotation := status.LastRotation.Time

	if spec.Schedule != "" {
		return isScheduleDue(spec.Schedule, lastRotation, now)
	}

	if spec.MaxAge != "" {
		return isMaxAgeDue(spec.MaxAge, lastRotation, now)
	}

	return false, time.Time{}
}

// NextRotationTime calculates when the next rotation will occur.
// Used to set RequeueAfter on the reconcile result.
func NextRotationTime(spec *secretfactoryv1alpha1.RotationSpec, fromTime time.Time) (time.Time, error) {
	if spec == nil {
		return time.Time{}, nil
	}

	if spec.Schedule != "" {
		sched, err := cronParser.Parse(spec.Schedule)
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid cron schedule %q: %w", spec.Schedule, err)
		}
		return sched.Next(fromTime), nil
	}

	if spec.MaxAge != "" {
		d, err := time.ParseDuration(spec.MaxAge)
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid maxAge duration %q: %w", spec.MaxAge, err)
		}
		if d < minRotationInterval {
			return time.Time{}, fmt.Errorf("maxAge %q must be at least %s", spec.MaxAge, minRotationInterval)
		}
		return fromTime.Add(d), nil
	}

	return time.Time{}, nil
}

func isScheduleDue(schedule string, lastRotation, now time.Time) (bool, time.Time) {
	sched, err := cronParser.Parse(schedule)
	if err != nil {
		return false, time.Time{}
	}

	nextAfterLast := sched.Next(lastRotation)
	nextAfterNow := sched.Next(now)

	if now.After(nextAfterLast) || now.Equal(nextAfterLast) {
		return true, nextAfterNow
	}
	return false, nextAfterLast
}

func isMaxAgeDue(maxAge string, lastRotation, now time.Time) (bool, time.Time) {
	d, err := time.ParseDuration(maxAge)
	if err != nil || d < minRotationInterval {
		return false, time.Time{}
	}

	expiresAt := lastRotation.Add(d)
	if now.After(expiresAt) || now.Equal(expiresAt) {
		return true, now.Add(d)
	}
	return false, expiresAt
}
