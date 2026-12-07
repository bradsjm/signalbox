// Contract: buildCreate translates a ContainerSpec into the exact daemon
// create arguments from TDS 5.4.3 (names, labels, capability drop,
// no-new-privileges, PID limit, CPU/memory, init, no privileged, log
// driver, read-only root with tmpfs).
// Defect: a wrong flag (for example a missing CapDrop or a privileged
// container) would weaken every server container without a visible failure.
// No stronger test covers this: integration tests only run one policy shape
// and never assert the full flag set.
package docker

import (
	"strings"
	"testing"
)

// TestBuildCreate checks the create arguments against literal policy values.
func TestBuildCreate(t *testing.T) {
	// r holds a runtime with a fixed install ID for label assertions.
	r := New("install-123")
	// spec holds a read-only HTTP spec exercising every policy branch.
	spec := ContainerSpec{
		Slug: "github", Revision: "7", Image: "img:1",
		Entrypoint: []string{"/bin/entry"},
		Cmd:        []string{"/echo-mcp", "-transport", "http"},
		Env:        []string{"A=1"}, CPUs: 1, MemoryMiB: 1024,
		Network:        "network",
		Mounts:         []Mount{{Type: "bind", Source: "/data", Target: "/data", ReadOnly: true}},
		ReadOnlyRootFS: true, HTTPPort: 8080, CacheVolume: "sb-cache-github",
	}
	// cfg, hostCfg hold the translated create arguments.
	cfg, hostCfg, err := r.buildCreate(spec, false)
	if err != nil {
		t.Fatalf("buildCreate() error = %v", err)
	}
	if cfg.Image != "img:1" {
		t.Errorf("Image = %q", cfg.Image)
	}
	if len(cfg.Entrypoint) != 1 || cfg.Entrypoint[0] != "/bin/entry" {
		t.Errorf("Entrypoint = %v", cfg.Entrypoint)
	}
	if len(cfg.Cmd) != 3 || cfg.Cmd[0] != "/echo-mcp" {
		t.Errorf("Cmd = %v", cfg.Cmd)
	}
	if len(cfg.Env) != 1 || cfg.Env[0] != "A=1" {
		t.Errorf("Env = %v", cfg.Env)
	}
	// labels holds the expected gateway label set.
	labels := map[string]string{
		"dev.signalbox.managed":  "true",
		"dev.signalbox.install":  "install-123",
		"dev.signalbox.server":   "github",
		"dev.signalbox.revision": "7",
	}
	for k, want := range labels {
		if cfg.Labels[k] != want {
			t.Errorf("Labels[%q] = %q, want %q", k, cfg.Labels[k], want)
		}
	}
	if _, ok := cfg.Labels["dev.signalbox.role"]; ok {
		t.Errorf("Labels has unexpected role label: %v", cfg.Labels)
	}
	if hostCfg.Init == nil || !*hostCfg.Init {
		t.Errorf("Init not true")
	}
	if len(hostCfg.CapDrop) != 1 || hostCfg.CapDrop[0] != "ALL" {
		t.Errorf("CapDrop = %v, want [ALL]", hostCfg.CapDrop)
	}
	if len(hostCfg.SecurityOpt) != 1 || hostCfg.SecurityOpt[0] != "no-new-privileges" {
		t.Errorf("SecurityOpt = %v", hostCfg.SecurityOpt)
	}
	if hostCfg.PidsLimit == nil || *hostCfg.PidsLimit != 512 {
		t.Errorf("PidsLimit = %v, want 512", hostCfg.PidsLimit)
	}
	if hostCfg.NanoCPUs != 1000000000 {
		t.Errorf("NanoCPUs = %d, want 1000000000", hostCfg.NanoCPUs)
	}
	if hostCfg.Memory != 1073741824 {
		t.Errorf("Memory = %d, want 1073741824", hostCfg.Memory)
	}
	if string(hostCfg.RestartPolicy.Name) != "no" {
		t.Errorf("RestartPolicy = %q, want no", hostCfg.RestartPolicy.Name)
	}
	if hostCfg.LogConfig.Type != "json-file" || hostCfg.LogConfig.Config["max-size"] != "10m" || hostCfg.LogConfig.Config["max-file"] != "3" {
		t.Errorf("LogConfig = %+v", hostCfg.LogConfig)
	}
	if hostCfg.Privileged {
		t.Errorf("Privileged must be false")
	}
	if !hostCfg.ReadonlyRootfs {
		t.Errorf("ReadonlyRootfs must be true")
	}
	if hostCfg.Tmpfs["/tmp"] == "" {
		t.Errorf("Tmpfs missing /tmp entry: %v", hostCfg.Tmpfs)
	}
	// targets holds the mount targets for the mount assertions.
	targets := map[string]bool{}
	for _, m := range hostCfg.Mounts {
		targets[string(m.Target)] = bool(m.ReadOnly)
	}
	if !targets["/data"] {
		t.Errorf("bind mount /data missing or not read-only: %+v", hostCfg.Mounts)
	}
	if _, ok := targets["/cache"]; !ok {
		t.Errorf("cache volume mount missing: %+v", hostCfg.Mounts)
	}
	if len(cfg.ExposedPorts) != 1 {
		t.Errorf("HTTPPort 8080 must expose one container port, got %v", cfg.ExposedPorts)
	}
	if string(hostCfg.NetworkMode) != "default" {
		t.Errorf("NetworkMode = %q, want default", hostCfg.NetworkMode)
	}
}

// TestBuildCreateStdio checks the stdio attach flags and container names.
func TestBuildCreateStdio(t *testing.T) {
	// r holds a runtime with a fixed install ID.
	r := New("install-123")
	// spec holds a minimal stdio spec.
	spec := ContainerSpec{Slug: "s", Revision: "1", Image: "img", CPUs: 2, MemoryMiB: 512, Network: "network"}
	// cfg, hostCfg hold the stdio create arguments.
	cfg, hostCfg, err := r.buildCreate(spec, true)
	if err != nil {
		t.Fatalf("buildCreate() error = %v", err)
	}
	if !cfg.OpenStdin || cfg.StdinOnce || !cfg.AttachStdin || !cfg.AttachStdout || !cfg.AttachStderr || cfg.Tty {
		t.Errorf("stdio attach flags wrong: %+v", cfg)
	}
	if cfg.User != "" {
		t.Errorf("User = %q, want empty default", cfg.User)
	}
	if len(hostCfg.CapDrop) != 1 || hostCfg.CapDrop[0] != "ALL" {
		t.Errorf("default CapDrop = %v, want [ALL]", hostCfg.CapDrop)
	}
	if name := r.containerName(spec); name != "sb-ll-123-s-1" {
		t.Errorf("containerName() = %q, want sb-ll-123-s-1", name)
	}
	// testSpec holds a wizard test spec.
	testSpec := ContainerSpec{Slug: "s", Revision: "1", Image: "img", CPUs: 1, MemoryMiB: 128, Network: "network", Test: true}
	if name := r.containerName(testSpec); !strings.HasPrefix(name, "sb-test-s-") {
		t.Errorf("test containerName() = %q, want sb-test-s- prefix", name)
	}
	// testCfg holds the create config for the test spec label check.
	testCfg, _, err := r.buildCreate(testSpec, true)
	if err != nil {
		t.Fatalf("buildCreate() error = %v", err)
	}
	if testCfg.Labels["dev.signalbox.role"] != "test" {
		t.Errorf("test container missing role label: %v", testCfg.Labels)
	}
	// keepSpec holds a spec with default capabilities kept.
	keepSpec := spec
	keepSpec.KeepDefaultCapabilities = true
	// keepCfg holds the create config without the capability drop.
	_, keepHost, kerr := r.buildCreate(keepSpec, true)
	if kerr != nil {
		t.Fatalf("buildCreate() error = %v", kerr)
	}
	if len(keepHost.CapDrop) != 0 {
		t.Errorf("KeepDefaultCapabilities must drop no capabilities, got %v", keepHost.CapDrop)
	}
}
