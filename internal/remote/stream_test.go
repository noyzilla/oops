package remote

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"strings"
	"testing"
)

type nopWriteCloser struct {
	io.Writer
	closed bool
}

func (w *nopWriteCloser) Close() error {
	w.closed = true
	return nil
}

type failingWriter struct {
	err error
}

func (w *failingWriter) Write(_ []byte) (int, error) {
	return 0, w.err
}

func (w *failingWriter) Close() error {
	return nil
}

func TestParseDockerImageInspectOutput(t *testing.T) {
	meta, err := parseDockerImageInspectOutput("myapp:v1", "linux arm64 52428800\n")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if meta.Reference != "myapp:v1" || meta.OS != "linux" || meta.Architecture != "arm64" || meta.SizeBytes != 52428800 {
		t.Fatalf("unexpected metadata: %+v", meta)
	}

	if _, err := parseDockerImageInspectOutput("myapp:v1", "linux arm64"); err == nil {
		t.Fatal("expected error on truncated inspect output")
	}
	if _, err := parseDockerImageInspectOutput("myapp:v1", "linux arm64 notanumber"); err == nil {
		t.Fatal("expected error on non-numeric image size")
	}
}

func TestBuildDockerSaveAndSSHLoadArgs(t *testing.T) {
	saveArgs, err := buildDockerSaveArgs([]string{"app:latest", "worker:v2"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantSave := []string{"save", "--", "app:latest", "worker:v2"}
	if strings.Join(saveArgs, "|") != strings.Join(wantSave, "|") {
		t.Fatalf("buildDockerSaveArgs = %v, want %v", saveArgs, wantSave)
	}

	if _, err := buildDockerSaveArgs(nil); err == nil {
		t.Fatal("expected error on empty image slice")
	}
	if _, err := buildDockerSaveArgs([]string{"--evil-flag"}); err == nil {
		t.Fatal("expected error on flag-prefixed image reference")
	}

	sshArgs, err := buildRemoteDockerLoadSSHArgs("user@prod.internal")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantSSH := []string{"-o", "StrictHostKeyChecking=accept-new", "user@prod.internal", "gzip -dc | docker load"}
	if strings.Join(sshArgs, "|") != strings.Join(wantSSH, "|") {
		t.Fatalf("buildRemoteDockerLoadSSHArgs = %v, want %v", sshArgs, wantSSH)
	}

	if _, err := buildRemoteDockerLoadSSHArgs("   "); err == nil {
		t.Fatal("expected error on blank SSH host")
	}
}

func TestStreamCompressedPipe_HappyPath(t *testing.T) {
	payload := "fake-docker-tar-archive-layer-bytes"
	var compressed bytes.Buffer
	dst := &nopWriteCloser{Writer: &compressed}

	err := streamCompressedPipe(
		strings.NewReader(payload),
		dst,
		nil,
		func() error { return nil },
		func() error { return nil },
	)
	if err != nil {
		t.Fatalf("unexpected stream error: %v", err)
	}
	if !dst.closed {
		t.Fatal("expected destination pipe to be closed")
	}

	gr, err := gzip.NewReader(&compressed)
	if err != nil {
		t.Fatalf("failed opening gzip stream: %v", err)
	}
	defer gr.Close()

	roundTrip, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("failed reading decompressed payload: %v", err)
	}
	if string(roundTrip) != payload {
		t.Fatalf("decompressed payload = %q, want %q", string(roundTrip), payload)
	}
}

func TestStreamCompressedPipe_SourceFailureOmitsValidGzipTrailer(t *testing.T) {
	var compressed bytes.Buffer
	dst := &nopWriteCloser{Writer: &compressed}
	srcBoom := errors.New("docker save exit status 1")

	err := streamCompressedPipe(
		strings.NewReader("partial-tar"),
		dst,
		nil,
		func() error { return srcBoom },
		func() error { return nil },
	)
	if !errors.Is(err, srcBoom) {
		t.Fatalf("expected source error %v, got %v", srcBoom, err)
	}

	// Because gw.Close() is intentionally skipped when source fails, reading to EOF must report an incomplete gzip stream.
	gr, gzErr := gzip.NewReader(&compressed)
	if gzErr == nil {
		_, readErr := io.ReadAll(gr)
		_ = gr.Close()
		if readErr == nil {
			t.Fatal("expected incomplete gzip stream when source fails mid-transfer")
		}
	}
}

func TestStreamCompressedPipe_DestinationWriteFailureKillsSource(t *testing.T) {
	killed := false
	dstBoom := errors.New("ssh connection reset")

	err := streamCompressedPipe(
		strings.NewReader(strings.Repeat("layer-data-", 4096)),
		&failingWriter{err: dstBoom},
		func() { killed = true },
		func() error { return nil },
		func() error { return dstBoom },
	)
	if !errors.Is(err, dstBoom) {
		t.Fatalf("expected destination error %v, got %v", dstBoom, err)
	}
	if !killed {
		t.Fatal("expected source process kill callback to be invoked on broken destination pipe")
	}
}
