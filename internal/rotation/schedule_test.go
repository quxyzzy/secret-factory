package rotation

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	secretfactoryv1alpha1 "github.com/quxyzzy/secret-factory/api/v1alpha1"
)

func TestIsRotationDue(t *testing.T) {
	t.Run("with nil spec", func(t *testing.T) {
		isDue, _ := IsRotationDue(nil, nil)
		if isDue {
			t.Errorf("expected false, got true")
		}
	})

	t.Run("with nil status (never rotated)", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{
			MaxAge: "24h",
		}
		isDue, _ := IsRotationDue(spec, nil)
		if isDue {
			t.Errorf("expected false for never-rotated, got true")
		}
	})

	t.Run("maxAge not due", func(t *testing.T) {
		now := metav1.NewTime(time.Now())
		spec := &secretfactoryv1alpha1.RotationSpec{
			MaxAge: "24h",
		}
		status := &secretfactoryv1alpha1.RotationStatus{
			LastRotation: &now,
		}
		isDue, _ := IsRotationDue(spec, status)
		if isDue {
			t.Errorf("expected false for recent rotation, got true")
		}
	})

	t.Run("maxAge due", func(t *testing.T) {
		twoHoursAgo := metav1.NewTime(time.Now().Add(-2 * time.Hour))
		spec := &secretfactoryv1alpha1.RotationSpec{
			MaxAge: "1h",
		}
		status := &secretfactoryv1alpha1.RotationStatus{
			LastRotation: &twoHoursAgo,
		}
		isDue, _ := IsRotationDue(spec, status)
		if !isDue {
			t.Errorf("expected true for expired maxAge, got false")
		}
	})

	t.Run("schedule not due", func(t *testing.T) {
		justNow := metav1.NewTime(time.Now())
		spec := &secretfactoryv1alpha1.RotationSpec{
			Schedule: "0 0 * * *", // midnight daily
		}
		status := &secretfactoryv1alpha1.RotationStatus{
			LastRotation: &justNow,
		}
		isDue, _ := IsRotationDue(spec, status)
		if isDue {
			t.Errorf("expected false for schedule not reached, got true")
		}
	})

	t.Run("schedule due", func(t *testing.T) {
		yesterday := metav1.NewTime(time.Now().Add(-25 * time.Hour))
		spec := &secretfactoryv1alpha1.RotationSpec{
			Schedule: "0 0 * * *", // midnight daily
		}
		status := &secretfactoryv1alpha1.RotationStatus{
			LastRotation: &yesterday,
		}
		isDue, _ := IsRotationDue(spec, status)
		if !isDue {
			t.Errorf("expected true for schedule due, got false")
		}
	})

	t.Run("invalid cron schedule", func(t *testing.T) {
		now := metav1.NewTime(time.Now())
		spec := &secretfactoryv1alpha1.RotationSpec{
			Schedule: "invalid",
		}
		status := &secretfactoryv1alpha1.RotationStatus{
			LastRotation: &now,
		}
		isDue, _ := IsRotationDue(spec, status)
		if isDue {
			t.Errorf("expected false for invalid cron, got true")
		}
	})

	t.Run("invalid maxAge duration", func(t *testing.T) {
		now := metav1.NewTime(time.Now())
		spec := &secretfactoryv1alpha1.RotationSpec{
			MaxAge: "not-a-duration",
		}
		status := &secretfactoryv1alpha1.RotationStatus{
			LastRotation: &now,
		}
		isDue, _ := IsRotationDue(spec, status)
		if isDue {
			t.Errorf("expected false for invalid maxAge, got true")
		}
	})
}

func TestNextRotationTime(t *testing.T) {
	t.Run("with nil spec", func(t *testing.T) {
		next, err := NextRotationTime(nil, time.Now())
		if err != nil {
			t.Errorf("expected no error, got %v", err)
		}
		if !next.IsZero() {
			t.Errorf("expected zero time, got %v", next)
		}
	})

	t.Run("valid cron schedule", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{
			Schedule: "0 0 * * *",
		}
		next, err := NextRotationTime(spec, time.Now())
		if err != nil {
			t.Errorf("expected no error, got %v", err)
		}
		if next.IsZero() {
			t.Errorf("expected future time, got zero")
		}
		if !next.After(time.Now()) {
			t.Errorf("expected time in future, got %v", next)
		}
	})

	t.Run("valid maxAge duration", func(t *testing.T) {
		now := time.Now()
		spec := &secretfactoryv1alpha1.RotationSpec{
			MaxAge: "72h",
		}
		next, err := NextRotationTime(spec, now)
		if err != nil {
			t.Errorf("expected no error, got %v", err)
		}
		if next.IsZero() {
			t.Errorf("expected future time, got zero")
		}
		expected := now.Add(72 * time.Hour)
		if !next.Equal(expected) {
			t.Errorf("expected %v, got %v", expected, next)
		}
	})

	t.Run("invalid cron schedule returns error", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{
			Schedule: "invalid",
		}
		_, err := NextRotationTime(spec, time.Now())
		if err == nil {
			t.Errorf("expected error for invalid cron, got nil")
		}
	})

	t.Run("invalid maxAge duration returns error", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{
			MaxAge: "not-a-duration",
		}
		_, err := NextRotationTime(spec, time.Now())
		if err == nil {
			t.Errorf("expected error for invalid maxAge, got nil")
		}
	})

	t.Run("schedule returns next occurrence", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{
			Schedule: "*/30 * * * *", // every 30 minutes
		}
		now := time.Now()
		next, _ := NextRotationTime(spec, now)
		// Should be within 30 minutes from now
		maxExpected := now.Add(31 * time.Minute)
		if !next.Before(maxExpected) {
			t.Errorf("expected next rotation within 31 minutes, got %v (current: %v)", next, now)
		}
	})
}

func TestNextRotationTimeWithStatus(t *testing.T) {
	t.Run("calculate next rotation after current rotation", func(t *testing.T) {
		lastRot := time.Now()
		spec := &secretfactoryv1alpha1.RotationSpec{
			MaxAge: "168h", // 7 days
		}
		next, _ := NextRotationTime(spec, lastRot)
		expected := lastRot.Add(168 * time.Hour)
		if !next.Equal(expected) {
			t.Errorf("expected %v, got %v", expected, next)
		}
	})
}

func TestValidate(t *testing.T) {
	t.Run("nil spec", func(t *testing.T) {
		if err := Validate(nil); err != nil {
			t.Errorf("expected no error, got %v", err)
		}
	})

	t.Run("maxAge 1ms rejected", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{MaxAge: "1ms"}
		if err := Validate(spec); err == nil {
			t.Errorf("expected error for 1ms maxAge, got nil")
		}
	})

	t.Run("maxAge -1h rejected", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{MaxAge: "-1h"}
		if err := Validate(spec); err == nil {
			t.Errorf("expected error for -1h maxAge, got nil")
		}
	})

	t.Run("maxAge 59m rejected", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{MaxAge: "59m"}
		if err := Validate(spec); err == nil {
			t.Errorf("expected error for 59m maxAge, got nil")
		}
	})

	t.Run("maxAge 1h accepted", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{MaxAge: "1h"}
		if err := Validate(spec); err != nil {
			t.Errorf("expected no error for 1h maxAge, got %v", err)
		}
	})

	t.Run("schedule every minute rejected", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{Schedule: "* * * * *"}
		if err := Validate(spec); err == nil {
			t.Errorf("expected error for every-minute schedule, got nil")
		}
	})

	t.Run("schedule daily accepted", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{Schedule: "0 3 * * *"}
		if err := Validate(spec); err != nil {
			t.Errorf("expected no error for daily schedule, got %v", err)
		}
	})

	t.Run("invalid cron schedule rejected", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{Schedule: "invalid"}
		if err := Validate(spec); err == nil {
			t.Errorf("expected error for invalid cron, got nil")
		}
	})
}

func TestNeedsStamp(t *testing.T) {
	t.Run("nil status", func(t *testing.T) {
		if !NeedsStamp(nil) {
			t.Errorf("expected true for nil status")
		}
	})

	t.Run("nil LastRotation", func(t *testing.T) {
		status := &secretfactoryv1alpha1.RotationStatus{}
		if !NeedsStamp(status) {
			t.Errorf("expected true for nil LastRotation")
		}
	})

	t.Run("LastRotation set", func(t *testing.T) {
		now := metav1.NewTime(time.Now())
		status := &secretfactoryv1alpha1.RotationStatus{LastRotation: &now}
		if NeedsStamp(status) {
			t.Errorf("expected false when LastRotation is set")
		}
	})
}

func TestIsRotationDueNilLastRotationNeedsStamp(t *testing.T) {
	t.Run("nil status: not due, next surfaced, stamp needed", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{MaxAge: "24h"}
		isDue, next := IsRotationDue(spec, nil)
		if isDue {
			t.Errorf("expected false for never-rotated, got true")
		}
		if next.IsZero() {
			t.Errorf("expected non-zero next rotation time for never-rotated spec")
		}
		if !NeedsStamp(nil) {
			t.Errorf("expected NeedsStamp true for nil status")
		}
	})

	t.Run("nil LastRotation field: not due, next surfaced, stamp needed", func(t *testing.T) {
		spec := &secretfactoryv1alpha1.RotationSpec{Schedule: "0 3 * * *"}
		status := &secretfactoryv1alpha1.RotationStatus{}
		isDue, next := IsRotationDue(spec, status)
		if isDue {
			t.Errorf("expected false for never-rotated, got true")
		}
		if next.IsZero() {
			t.Errorf("expected non-zero next rotation time for never-rotated spec")
		}
		if !NeedsStamp(status) {
			t.Errorf("expected NeedsStamp true for status with nil LastRotation")
		}
	})
}

func TestRotationWithPointers(t *testing.T) {
	t.Run("with pointer types", func(t *testing.T) {
		maxAge := "24h"
		spec := &secretfactoryv1alpha1.RotationSpec{
			MaxAge: maxAge,
		}
		lastRot := metav1.NewTime(time.Now().Add(-48 * time.Hour))
		nextRot := metav1.NewTime(time.Now().Add(24 * time.Hour))
		status := &secretfactoryv1alpha1.RotationStatus{
			LastRotation:  &lastRot,
			NextRotation:  &nextRot,
			RotationCount: 5,
		}
		// These should not panic
		isDue, nextTime := IsRotationDue(spec, status)
		if !isDue {
			t.Errorf("expected rotation to be due")
		}
		if nextTime.IsZero() {
			t.Errorf("expected next rotation time")
		}
	})
}
