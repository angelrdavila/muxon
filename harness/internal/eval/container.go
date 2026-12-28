package eval

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ContainerMount is one bind mount for an isolated execution.
type ContainerMount struct {
	Source   string
	Target   string
	ReadOnly bool
}

// ContainerSpec describes the only execution environment allowed for live
// candidate grading. Callers must not pass host paths other than the sanitized
// candidate and evaluator-owned inputs.
type ContainerSpec struct {
	Image       string
	ImageDigest string
	WorkDir     string
	Argv        []string
	Env         []string
	Network     bool
	ReadOnly    bool
	User        string
	CPUs        float64
	MemoryMB    int
	PIDs        int
	Timeout     time.Duration
	Mounts      []ContainerMount
	Tmpfs       []string
}

// ContainerResult is the outcome of one isolated execution.
type ContainerResult struct {
	ExitCode int
	Stdout   []byte
	Stderr   []byte
	TimedOut bool
}

// ContainerExecutor runs argv inside a pinned container. Implementations must
// never fall back to host execution.
type ContainerExecutor interface {
	Digest(ctx context.Context, image string) (string, error)
	Run(ctx context.Context, spec ContainerSpec) (ContainerResult, error)
}

// LiveReadiness is the evidence required before any live inference starts.
type LiveReadiness struct {
	Image       string `json:"image"`
	ImageDigest string `json:"image_digest"`
	NonRootUID  string `json:"non_root_uid"`
}

// CheckLiveReadiness verifies that a pinned, non-root container runtime is
// available. Any failure blocks live inference rather than falling back to the
// host.
func CheckLiveReadiness(ctx context.Context, executor ContainerExecutor, image string) (LiveReadiness, error) {
	if executor == nil {
		return LiveReadiness{}, fmt.Errorf("live grading requires a container executor; host execution is not allowed")
	}
	image = strings.TrimSpace(image)
	if image == "" {
		return LiveReadiness{}, fmt.Errorf("live grading requires a pinned container image")
	}
	digest, err := executor.Digest(ctx, image)
	if err != nil {
		return LiveReadiness{}, fmt.Errorf("resolve container image %q: %w", image, err)
	}
	if strings.TrimSpace(digest) == "" {
		return LiveReadiness{}, fmt.Errorf("container image %q has no immutable digest", image)
	}
	probeCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	result, err := executor.Run(probeCtx, ContainerSpec{
		Image: image, ImageDigest: digest, WorkDir: "/", Argv: []string{"id", "-u"},
		Env: []string{"PATH=/usr/local/bin:/usr/bin:/bin"}, ReadOnly: true, User: "65532:65532",
		Network: false, CPUs: 1, MemoryMB: 256, PIDs: 64, Timeout: 30 * time.Second,
	})
	if err != nil {
		return LiveReadiness{}, fmt.Errorf("container readiness probe: %w", err)
	}
	if result.TimedOut || result.ExitCode != 0 {
		return LiveReadiness{}, fmt.Errorf("container readiness probe failed: exit=%d timed_out=%t stderr=%s", result.ExitCode, result.TimedOut, strings.TrimSpace(string(result.Stderr)))
	}
	uid := strings.TrimSpace(string(result.Stdout))
	if uid == "" || uid == "0" {
		return LiveReadiness{}, fmt.Errorf("container readiness probe did not run as non-root: uid=%q", uid)
	}
	return LiveReadiness{Image: image, ImageDigest: digest, NonRootUID: uid}, nil
}

// DockerExecutor runs containers through the Docker CLI using hardening flags.
type DockerExecutor struct {
	Binary string
}

// NewDockerExecutor builds an executor for the docker CLI.
func NewDockerExecutor(binary string) *DockerExecutor {
	if binary == "" {
		binary = "docker"
	}
	return &DockerExecutor{Binary: binary}
}

// Digest resolves an immutable image ID.
func (d *DockerExecutor) Digest(ctx context.Context, image string) (string, error) {
	out, err := exec.CommandContext(ctx, d.Binary, "image", "inspect", "--format", "{{.Id}}", image).Output() //nolint:gosec // G204: configured docker binary with fixed arguments
	if err != nil {
		return "", fmt.Errorf("inspect %s: %w", image, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// Run executes argv in a hardened container. The environment is limited to the
// explicit spec values; provider credentials and MUXON_HOME never enter it.
func (d *DockerExecutor) Run(ctx context.Context, spec ContainerSpec) (ContainerResult, error) {
	if err := validateContainerSpec(spec); err != nil {
		return ContainerResult{}, err
	}
	argv := dockerRunArguments(spec)

	runCtx := ctx
	var cancel context.CancelFunc
	if spec.Timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, spec.Timeout)
		defer cancel()
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(runCtx, d.Binary, argv...) //nolint:gosec // G204: configured docker binary with a validated spec
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	result := ContainerResult{Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}
	if runCtx.Err() == context.DeadlineExceeded {
		result.TimedOut = true
		result.ExitCode = -1
		return result, nil
	}
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			result.ExitCode = exitErr.ExitCode()
			return result, nil
		}
		return result, err
	}
	return result, nil
}

func dockerRunArguments(spec ContainerSpec) []string {
	argv := []string{"run", "--rm", "--init"}
	if spec.Network {
		argv = append(argv, "--network", "bridge")
	} else {
		argv = append(argv, "--network", "none")
	}
	if spec.ReadOnly {
		argv = append(argv, "--read-only")
	}
	if spec.User != "" {
		argv = append(argv, "--user", spec.User)
	}
	if spec.CPUs > 0 {
		argv = append(argv, "--cpus", strconv.FormatFloat(spec.CPUs, 'f', -1, 64))
	}
	if spec.MemoryMB > 0 {
		argv = append(argv, "--memory", fmt.Sprintf("%dm", spec.MemoryMB))
	}
	if spec.PIDs > 0 {
		argv = append(argv, "--pids-limit", strconv.Itoa(spec.PIDs))
	}
	for _, tmpfs := range spec.Tmpfs {
		argv = append(argv, "--tmpfs", tmpfs)
	}
	for _, mount := range spec.Mounts {
		option := fmt.Sprintf("type=bind,src=%s,dst=%s", mount.Source, mount.Target)
		if mount.ReadOnly {
			option += ",readonly"
		}
		argv = append(argv, "--mount", option)
	}
	for _, env := range spec.Env {
		argv = append(argv, "-e", env)
	}
	if spec.WorkDir != "" {
		argv = append(argv, "-w", spec.WorkDir)
	}
	image := spec.Image
	if spec.ImageDigest != "" {
		image = spec.ImageDigest
	}
	argv = append(argv, image)
	return append(argv, spec.Argv...)
}

func validateContainerSpec(spec ContainerSpec) error {
	if strings.TrimSpace(spec.Image) == "" {
		return fmt.Errorf("container spec has an empty image")
	}
	for _, env := range spec.Env {
		key, _, _ := strings.Cut(env, "=")
		if secretEnvName(key) {
			return fmt.Errorf("container spec must not pass secret environment variable %q", key)
		}
	}
	for _, mount := range spec.Mounts {
		if !filepath.IsAbs(mount.Source) || !filepath.IsAbs(mount.Target) {
			return fmt.Errorf("container mount %s -> %s must use absolute paths", mount.Source, mount.Target)
		}
	}
	return nil
}

func secretEnvName(key string) bool {
	key = strings.ToUpper(key)
	for _, marker := range []string{"API_KEY", "TOKEN", "SECRET", "PASSWORD", "CREDENTIAL"} {
		if strings.Contains(key, marker) {
			return true
		}
	}
	return false
}

// FakeContainerExecutor is a deterministic executor for unit tests. It records
// every spec and returns configured results in order.
type FakeContainerExecutor struct {
	DigestValue string
	DigestErr   error
	Results     []ContainerResult
	Err         error
	Specs       []ContainerSpec
}

// Digest implements ContainerExecutor.
func (f *FakeContainerExecutor) Digest(context.Context, string) (string, error) {
	return f.DigestValue, f.DigestErr
}

// Run implements ContainerExecutor.
func (f *FakeContainerExecutor) Run(_ context.Context, spec ContainerSpec) (ContainerResult, error) {
	f.Specs = append(f.Specs, spec)
	if f.Err != nil {
		return ContainerResult{}, f.Err
	}
	if len(f.Results) == 0 {
		return ContainerResult{ExitCode: 0, Stdout: []byte("65532\n")}, nil
	}
	result := f.Results[0]
	f.Results = f.Results[1:]
	return result, nil
}
