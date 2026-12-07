package cmd

import (
	"fmt"
	"strings"

	"github.com/noyzilla/oops/internal/remote"
	"github.com/spf13/cobra"
)

func newPushCmd() *cobra.Command {
	var pushRemoteFlag string

	cmd := &cobra.Command{
		Use:   "push <image>... [@<remote>]",
		Short: "Streams local Docker images directly to a remote server over SSH",
		Long:  "Saves one or more local Docker images, compresses the archive stream with gzip, and loads them directly into the remote server Docker daemon over SSH without an external registry.",
		RunE: func(cmd *cobra.Command, args []string) error {
			images, argRemote, err := parseImagePushArgs(args)
			if err != nil {
				return err
			}

			flagRemote := strings.TrimPrefix(strings.TrimSpace(pushRemoteFlag), "@")
			if flagRemote != "" && argRemote != "" && flagRemote != argRemote {
				return fmt.Errorf("conflicting remote targets specified: '@%s' and '--remote %s'", argRemote, pushRemoteFlag)
			}
			if flagRemote != "" {
				argRemote = flagRemote
			}

			if len(images) == 0 {
				return fmt.Errorf("at least one container image is required (usage: oops push <image>... [@<remote>])")
			}

			workDir := ResolveWorkDir(targetDir)
			remoteName, sshHost, err := resolveImagePushRemote(workDir, argRemote)
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			errOut := cmd.ErrOrStderr()

			for _, img := range images {
				meta, inspectErr := remote.InspectLocalDockerImage(img)
				if inspectErr != nil {
					return inspectErr
				}
				fmt.Fprintf(out, "==> Verified local image '%s' (%s/%s, %s)\n",
					meta.Reference, meta.OS, meta.Architecture, formatByteSize(meta.SizeBytes))
			}

			fmt.Fprintf(out, "==> Streaming %d image(s) to '@%s' (%s) over SSH...\n", len(images), remoteName, sshHost)
			if err := remote.StreamDockerImageSSH(images, sshHost, out, errOut); err != nil {
				return err
			}

			fmt.Fprintf(out, "==> Image push complete on '@%s'. Run 'oops rx @%s up [/<stack>]' to start or recreate services.\n", remoteName, remoteName)
			return nil
		},
	}

	cmd.Flags().StringVarP(&pushRemoteFlag, "remote", "r", "", "Target remote server name (default: @prod or first registered remote)")
	return cmd
}

func parseImagePushArgs(args []string) (images []string, remoteName string, err error) {
	seen := make(map[string]bool)
	for _, raw := range args {
		arg := strings.TrimSpace(raw)
		if arg == "" {
			continue
		}
		if strings.HasPrefix(arg, "@") {
			clean := strings.TrimPrefix(arg, "@")
			if clean == "" {
				return nil, "", fmt.Errorf("invalid empty remote target '@'")
			}
			if remoteName != "" && remoteName != clean {
				return nil, "", fmt.Errorf("multiple remote targets specified ('@%s' and '@%s')", remoteName, clean)
			}
			remoteName = clean
			continue
		}
		if strings.HasPrefix(arg, "-") {
			return nil, "", fmt.Errorf("invalid image reference %q", arg)
		}
		if !seen[arg] {
			seen[arg] = true
			images = append(images, arg)
		}
	}
	return images, remoteName, nil
}

func resolveImagePushRemote(workDir, explicitRemote string) (remoteName string, sshHost string, err error) {
	clean := strings.TrimPrefix(strings.TrimSpace(explicitRemote), "@")
	if clean == "" {
		remotes, _ := remote.ListRemotes(workDir)
		if len(remotes) == 0 {
			return "", "", fmt.Errorf("no remote server specified and no registered remote found in '%s'. Run 'oops remote connect @<host>' or specify '@<remote>'", workDir)
		}
		clean = resolveDefaultServer(workDir)
	}

	host := resolveSSHTarget(workDir, clean)
	if strings.TrimSpace(host) == "" {
		return "", "", fmt.Errorf("could not resolve SSH host for '@%s'", clean)
	}
	return clean, host, nil
}

func formatByteSize(sizeBytes int64) string {
	const mb = 1024 * 1024
	if sizeBytes >= mb {
		return fmt.Sprintf("%.1f MB", float64(sizeBytes)/float64(mb))
	}
	const kb = 1024
	if sizeBytes >= kb {
		return fmt.Sprintf("%.1f KB", float64(sizeBytes)/float64(kb))
	}
	return fmt.Sprintf("%d B", sizeBytes)
}
