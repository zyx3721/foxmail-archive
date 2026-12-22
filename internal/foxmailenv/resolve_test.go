package foxmailenv

import (
	"path/filepath"
	"testing"
)

func TestResolveRootDoesNotFallbackWhenDetectionFails(t *testing.T) {
	t.Setenv("FOXMAIL_ROOT", "")
	calls := 0
	res := resolveRoot("", func() string {
		calls++
		return ""
	})
	if res.Root != "" || res.Source != "none" {
		t.Fatalf("unexpected resolution: %+v", res)
	}
	if calls != 1 {
		t.Fatalf("detector calls = %d, want 1", calls)
	}
}

func TestResolveRootConfiguredSkipsDetection(t *testing.T) {
	t.Setenv("FOXMAIL_ROOT", "")
	configured := filepath.Join(t.TempDir(), "configured")
	detected := filepath.Join(t.TempDir(), "detected")
	called := false
	res := resolveRoot(configured, func() string {
		called = true
		return detected
	})
	if called {
		t.Fatal("detector must not run when a configured root exists")
	}
	if res.Root != configured || res.Source != "configured" {
		t.Fatalf("unexpected resolution: %+v", res)
	}
}

func TestResolveRootUsesDetectedRoot(t *testing.T) {
	t.Setenv("FOXMAIL_ROOT", "")
	detected := filepath.Join(t.TempDir(), "detected")
	res := resolveRoot("", func() string { return detected })
	if res.Root != detected || res.Source != "detected" {
		t.Fatalf("unexpected resolution: %+v", res)
	}
}

func TestResolveRootEnvOverridesWithoutDetection(t *testing.T) {
	override := filepath.Join(t.TempDir(), "override")
	t.Setenv("FOXMAIL_ROOT", override)
	called := false
	res := resolveRoot(filepath.Join(t.TempDir(), "configured"), func() string {
		called = true
		return "detected"
	})
	if called {
		t.Fatal("detector must not run when FOXMAIL_ROOT is set")
	}
	if res.Root != filepath.Clean(override) || res.Source != "env" {
		t.Fatalf("unexpected resolution: %+v", res)
	}
}
