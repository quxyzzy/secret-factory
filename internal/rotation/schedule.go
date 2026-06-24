package rotation

import (
	"fmt"
	"time"

	"github.com/robfig/cron/v3"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

// IsRotationDue checks if a secret rotation is due based on the rotation spec and status.
// Returns (isDue, nextRotationTime). nextRotationTime is zero if no rotation is configured.
func IsRotationDue(spec *secretfactoryv1alpha1.RotationSpec, status *secretfactoryv1alpha1.RotationStatus) (bool, time.Time) {
	if spec == nil {
		return false, time.Time{}
	}

	now := time.Now()
	lastRotation := time.Time{}
	if status != nil && status.LastRotation != nil {
		lastRotation = status.LastRotation.Time
	}

	// If never rotated, rotation is not due (initial creation handled by normal reconcile)
	if lastRotation.IsZero() {
		return false, time.Time{}
	}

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
		parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
		sched, err := parser.Parse(spec.Schedule)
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
		return fromTime.Add(d), nil
	}

	return time.Time{}, nil
}

func isScheduleDue(schedule string, lastRotation, now time.Time) (bool, time.Time) {
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	sched, err := parser.Parse(schedule)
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
	if err != nil {
		return false, time.Time{}
	}

	expiresAt := lastRotation.Add(d)
	if now.After(expiresAt) || now.Equal(expiresAt) {
		return true, now.Add(d)
	}
	return false, expiresAt
}
