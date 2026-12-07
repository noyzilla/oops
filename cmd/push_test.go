package cmd

import (
	"strings"
	"testing"

	"github.com/noyzilla/oops/internal/remote"
)

func TestParseImagePushArgs(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantImages []string
		wantRemote string
		wantErr    bool
	}{
		{
			name:       "single image and trailing remote",
			args:       []string{"laksap-fbs:latest", "@remote-home"},
			wantImages: []string{"laksap-fbs:latest"},
			wantRemote: "remote-home",
		},
		{
			name:       "leading remote and multiple deduplicated images",
			args:       []string{"@prod", "web:v1", "worker:v1", "web:v1"},
			wantImages: []string{"web:v1", "worker:v1"},
			wantRemote: "prod",
		},
		{
			name:       "images only uses default remote fallback later",
			args:       []string{"favfab:latest"},
			wantImages: []string{"favfab:latest"},
			wantRemote: "",
		},
		{
			name:    "multiple conflicting remotes rejected",
			args:    []string{"app:latest", "@prod", "@staging"},
			wantErr: true,
		},
		{
			name:    "empty @ sigil rejected",
			args:    []string{"app:latest", "@"},
			wantErr: true,
		},
		{
			name:    "flag-like image reference rejected",
			args:    []string{"-badref"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotImages, gotRemote, err := parseImagePushArgs(tt.args)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for args %v, got nil", tt.args)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotRemote != tt.wantRemote {
				t.Fatalf("remote = %q, want %q", gotRemote, tt.wantRemote)
			}
			if strings.Join(gotImages, ",") != strings.Join(tt.wantImages, ",") {
				t.Fatalf("images = %v, want %v", gotImages, tt.wantImages)
			}
		})
	}
}

func TestResolveImagePushRemote(t *testing.T) {
	emptyDir := t.TempDir()

	// Without registered remotes and no explicit @remote, resolution must fail fast.
	if _, _, err := resolveImagePushRemote(emptyDir, ""); err == nil {
		t.Fatal("expected error when no remote is specified and workspace has no registered remotes")
	}

	// Ad-hoc SSH target works even without a local capsule.
	rName, host, err := resolveImagePushRemote(emptyDir, "@deploy@192.168.1.20")
	if err != nil {
		t.Fatalf("unexpected error for ad-hoc remote: %v", err)
	}
	if rName != "deploy@192.168.1.20" || host != "deploy@192.168.1.20" {
		t.Fatalf("got (%q, %q), want (deploy@192.168.1.20, deploy@192.168.1.20)", rName, host)
	}

	// Registered capsule resolves default server and reads host from remote.yaml.
	boxDir := t.TempDir()
	if err := remote.SaveConfig(boxDir, "home", &remote.Config{
		Host: "pi@home.internal",
		Path: "~/oopsbox",
	}); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	defName, defHost, err := resolveImagePushRemote(boxDir, "")
	if err != nil {
		t.Fatalf("unexpected error resolving default registered remote: %v", err)
	}
	if defName != "home" || defHost != "pi@home.internal" {
		t.Fatalf("got (%q, %q), want (home, pi@home.internal)", defName, defHost)
	}
}

func TestHandleDynamicRxBlocksPush(t *testing.T) {
	handled, err := HandleDynamicRxCommands([]string{"rx", "@prod", "push", "app:latest"})
	if !handled || err == nil {
		t.Fatalf("expected 'oops rx push' to be intercepted and rejected, got handled=%v err=%v", handled, err)
	}
}
