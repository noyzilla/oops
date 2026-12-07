package remote

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

func buildLocalTarArgs(osName string, tailArgs ...string) []string {
	var args []string
	if osName == "darwin" {
		args = append(args, "--no-xattrs", "--no-mac-metadata")
	}
	args = append(args, tailArgs...)
	return args
}

func newLocalTarCommand(tailArgs ...string) *exec.Cmd {
	args := buildLocalTarArgs(runtime.GOOS, tailArgs...)
	cmd := exec.Command("tar", args...)
	cmd.Env = append(os.Environ(), "COPYFILE_DISABLE=1")
	return cmd
}

// StreamTarSSH streams files from local source dir into remote path via tar over SSH.
// Exclude patterns can be provided (e.g. "*.local.yaml", "@*", ".git", "remote.yaml").
func StreamTarSSH(srcDir string, excludes []string, sshHost, remoteTargetDir string) error {
	mkdirCmd := fmt.Sprintf("mkdir -p %s", remoteTargetDir)
	if err := ExecuteSSH(sshHost, mkdirCmd, nil, os.Stderr); err != nil {
		return fmt.Errorf("failed creating remote target directory: %w", err)
	}

	var tarArgs []string
	tarArgs = append(tarArgs, "-czf", "-")
	for _, ex := range excludes {
		tarArgs = append(tarArgs, "--exclude", ex)
	}
	tarArgs = append(tarArgs, "-C", srcDir, ".")

	tarCmd := newLocalTarCommand(tarArgs...)

	extractCmd := fmt.Sprintf("tar -xzf - -C %s", remoteTargetDir)
	sshArgs := []string{
		"-o", "StrictHostKeyChecking=accept-new",
		sshHost,
		extractCmd,
	}
	sshCmd := exec.Command("ssh", sshArgs...)

	pipeReader, pipeWriter := io.Pipe()
	tarCmd.Stdout = pipeWriter
	tarCmd.Stderr = os.Stderr
	sshCmd.Stdin = pipeReader
	sshCmd.Stdout = os.Stdout
	sshCmd.Stderr = os.Stderr

	if err := tarCmd.Start(); err != nil {
		return fmt.Errorf("failed starting local tar: %w", err)
	}
	if err := sshCmd.Start(); err != nil {
		_ = pipeWriter.Close()
		return fmt.Errorf("failed starting remote ssh extract: %w", err)
	}

	tarErr := tarCmd.Wait()
	_ = pipeWriter.Close()
	sshErr := sshCmd.Wait()

	if tarErr != nil {
		return fmt.Errorf("local tar failed: %w", tarErr)
	}
	if sshErr != nil {
		return fmt.Errorf("remote extract failed: %w", sshErr)
	}

	return nil
}

// StreamTarFilesSSH streams specific relative files or directories from local source dir into remote path via tar over SSH.
func StreamTarFilesSSH(srcDir string, relativePaths []string, sshHost, remoteTargetDir string) error {
	if len(relativePaths) == 0 {
		return nil
	}

	mkdirCmd := fmt.Sprintf("mkdir -p %s", remoteTargetDir)
	if err := ExecuteSSH(sshHost, mkdirCmd, nil, os.Stderr); err != nil {
		return fmt.Errorf("failed creating remote target directory: %w", err)
	}

	var tarArgs []string
	tarArgs = append(tarArgs, "-czf", "-", "-C", srcDir)
	tarArgs = append(tarArgs, relativePaths...)

	tarCmd := newLocalTarCommand(tarArgs...)

	extractCmd := fmt.Sprintf("tar -xzf - -C %s", remoteTargetDir)
	sshArgs := []string{
		"-o", "StrictHostKeyChecking=accept-new",
		sshHost,
		extractCmd,
	}
	sshCmd := exec.Command("ssh", sshArgs...)

	pipeReader, pipeWriter := io.Pipe()
	tarCmd.Stdout = pipeWriter
	tarCmd.Stderr = os.Stderr
	sshCmd.Stdin = pipeReader
	sshCmd.Stdout = os.Stdout
	sshCmd.Stderr = os.Stderr

	if err := tarCmd.Start(); err != nil {
		return fmt.Errorf("failed starting local tar: %w", err)
	}
	if err := sshCmd.Start(); err != nil {
		_ = pipeWriter.Close()
		return fmt.Errorf("failed starting remote ssh extract: %w", err)
	}

	tarErr := tarCmd.Wait()
	_ = pipeWriter.Close()
	sshErr := sshCmd.Wait()

	if tarErr != nil {
		return fmt.Errorf("local tar failed: %w", tarErr)
	}
	if sshErr != nil {
		return fmt.Errorf("remote extract failed: %w", sshErr)
	}

	return nil
}

// ExecuteSSH runs a command on remote host via SSH with specified stdout and stderr.
func ExecuteSSH(sshHost, cmdStr string, stdout, stderr io.Writer) error {
	sshArgs := []string{
		"-o", "StrictHostKeyChecking=accept-new",
		sshHost,
		cmdStr,
	}
	cmd := exec.Command("ssh", sshArgs...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

// LocalImageMetadata describes a verified local container image prior to SSH streaming.
type LocalImageMetadata struct {
	Reference    string
	OS           string
	Architecture string
	SizeBytes    int64
}

func parseDockerImageInspectOutput(imageRef, raw string) (*LocalImageMetadata, error) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) < 3 {
		return nil, fmt.Errorf("unexpected docker inspect output for %q: %q", imageRef, strings.TrimSpace(raw))
	}
	sizeBytes, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid image size in docker inspect output for %q: %w", imageRef, err)
	}
	return &LocalImageMetadata{
		Reference:    imageRef,
		OS:           fields[0],
		Architecture: fields[1],
		SizeBytes:    sizeBytes,
	}, nil
}

// InspectLocalDockerImage verifies that imageRef exists in the local Docker daemon and returns its platform and size.
func InspectLocalDockerImage(imageRef string) (*LocalImageMetadata, error) {
	ref := strings.TrimSpace(imageRef)
	if ref == "" || strings.HasPrefix(ref, "-") {
		return nil, fmt.Errorf("invalid docker image reference %q", imageRef)
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.Command("docker", "image", "inspect", "--format", "{{.Os}} {{.Architecture}} {{.Size}}", "--", ref)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return nil, fmt.Errorf("local docker image %q not found (%s)", ref, errMsg)
		}
		return nil, fmt.Errorf("local docker image %q not found: %w", ref, err)
	}

	return parseDockerImageInspectOutput(ref, stdout.String())
}

func buildDockerSaveArgs(images []string) ([]string, error) {
	if len(images) == 0 {
		return nil, fmt.Errorf("at least one image reference is required")
	}
	args := make([]string, 0, len(images)+2)
	args = append(args, "save", "--")
	for _, raw := range images {
		ref := strings.TrimSpace(raw)
		if ref == "" || strings.HasPrefix(ref, "-") {
			return nil, fmt.Errorf("invalid docker image reference %q", raw)
		}
		args = append(args, ref)
	}
	return args, nil
}

func buildRemoteDockerLoadSSHArgs(sshHost string) ([]string, error) {
	host := strings.TrimSpace(sshHost)
	if host == "" {
		return nil, fmt.Errorf("remote SSH host is required")
	}
	return []string{
		"-o", "StrictHostKeyChecking=accept-new",
		host,
		"gzip -dc | docker load",
	}, nil
}

func streamCompressedPipe(
	src io.Reader,
	dst io.WriteCloser,
	killSrc func(),
	waitSrc func() error,
	waitDst func() error,
) error {
	gw := gzip.NewWriter(dst)
	_, copyErr := io.Copy(gw, src)
	if copyErr != nil && killSrc != nil {
		killSrc()
	}

	srcErr := waitSrc()
	var gzCloseErr error
	if copyErr == nil && srcErr == nil {
		gzCloseErr = gw.Close()
	}

	dstCloseErr := dst.Close()
	dstErr := waitDst()

	if srcErr != nil {
		return fmt.Errorf("local docker save failed: %w", srcErr)
	}
	if dstErr != nil {
		return fmt.Errorf("remote docker load failed: %w", dstErr)
	}
	if copyErr != nil {
		return fmt.Errorf("failed streaming compressed image archive: %w", copyErr)
	}
	if gzCloseErr != nil {
		return fmt.Errorf("failed finalizing gzip image stream: %w", gzCloseErr)
	}
	if dstCloseErr != nil {
		return fmt.Errorf("failed closing remote SSH stream: %w", dstCloseErr)
	}
	return nil
}

// StreamDockerImageSSH saves local Docker images, compresses the archive stream with gzip, and loads them into the remote Docker daemon over SSH.
func StreamDockerImageSSH(images []string, sshHost string, stdout, stderr io.Writer) error {
	saveArgs, err := buildDockerSaveArgs(images)
	if err != nil {
		return err
	}
	sshArgs, err := buildRemoteDockerLoadSSHArgs(sshHost)
	if err != nil {
		return err
	}

	saveCmd := exec.Command("docker", saveArgs...)
	saveCmd.Stderr = stderr
	saveStdout, err := saveCmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("failed creating docker save stdout pipe: %w", err)
	}

	sshCmd := exec.Command("ssh", sshArgs...)
	sshCmd.Stdout = stdout
	sshCmd.Stderr = stderr
	sshStdin, err := sshCmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("failed creating ssh stdin pipe: %w", err)
	}

	if err := saveCmd.Start(); err != nil {
		return fmt.Errorf("failed starting local docker save: %w", err)
	}
	if err := sshCmd.Start(); err != nil {
		if saveCmd.Process != nil {
			_ = saveCmd.Process.Kill()
		}
		_ = saveCmd.Wait()
		return fmt.Errorf("failed starting remote ssh docker load: %w", err)
	}

	killSrc := func() {
		if saveCmd.Process != nil {
			_ = saveCmd.Process.Kill()
		}
	}

	return streamCompressedPipe(saveStdout, sshStdin, killSrc, saveCmd.Wait, sshCmd.Wait)
}
