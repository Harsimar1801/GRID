package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"grid.local/grid/internal/artifact"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/tailnet"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

type Objects struct {
	Address, Access, Secret, Bucket string
	Secure                          bool
}

type Config struct {
	HideGPU            bool
	RuntimeProfiles    runtimeprofile.Registry
	RuntimeCacheBytes  int64
	Project            *project.Package
	PythonApproval     *pythonjob.Approval
	NativeApproval     *nativejob.Approval
	NativeBundle       string
	JavaApproval       *javajob.Approval
	BuildApproval      *buildjob.Approval
	VideoApproval      *videojob.Approval
	RenderApproval     *renderjob.Approval
	RenderGPU          string
	RenderScene        string
	ScientificApproval *sciencejob.Approval
	ScientificGPU      string
	BuildBundle        string
	JavaBundle         string
	PythonBundle       string
	// Set only by the managed desktop after validating the enrolled bundle.
	WorkerFingerprint            string
	TLSDir                       string
	HTTP                         string
	ShutdownTimeout              time.Duration
	CheckpointRetention          time.Duration
	ArtifactQuota                int64
	ArtifactRetention            time.Duration
	RPC, Token, Database, Redis  string
	LANWorkers                   bool
	TailscaleWorkers             bool
	Objects                      Objects
	DatasetMaxFile, DatasetQuota int64
	Offer                        scheduler.Offer
	LeaseSeconds                 int
	Scheduling                   scheduler.Policy
	Health                       execution.HealthPolicy
	Participate                  bool
	Power                        execution.PowerPolicy
	WorkerStateDir               string
	MaxConcurrentTasks           int
	TelemetryInterval            time.Duration
	ExecutionImageID             string
	ExecutionTimeout             time.Duration
}

func Load(role string) (Config, error) {
	// Read configuration without exporting unrelated secrets to child
	// processes. Explicit environment settings still take precedence.
	local, err := godotenv.Read()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, errors.New("cannot parse .env")
	}
	get := func(key string) string {
		if value, ok := os.LookupEnv(key); ok {
			return value
		}
		return local[key]
	}
	var level slog.Level
	if v := get("GRID_LOG_LEVEL"); v != "" {
		if err := level.UnmarshalText([]byte(v)); err != nil {
			return Config{}, errors.New("invalid GRID_LOG_LEVEL")
		}
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level})).With("component", role))
	return read(role, get)
}

// WorkerSettings validates an explicit profile without reading the process
// environment, operator configuration or a working-directory .env file.
func WorkerSettings(values map[string]string) (Config, error) {
	return read("worker", func(key string) string { return values[key] })
}

func read(role string, get func(string) string) (Config, error) {
	var c Config
	if role == "runtime" {
		c.WorkerStateDir = get("GRID_WORKER_STATE_DIR")
		err := c.readRuntimeProfiles(get, false)
		return c, err
	}
	if role == "worker" {
		switch get("GRID_PARTICIPATE") {
		case "", "false":
			return c, nil
		case "true":
			c.Participate = true
		default:
			return c, errors.New("GRID_PARTICIPATE must be true or false")
		}
	}
	c.TLSDir = get("GRID_TLS_DIR")
	if c.TLSDir == "" {
		c.TLSDir = ".grid"
	}
	c.RPC = get("GRID_RPC_ADDR")
	if !validAddress(c.RPC, false) || role == "worker" && !WorkerEndpoint(c.RPC) {
		return c, errors.New("invalid GRID_RPC_ADDR")
	}
	if role != "worker" {
		c.Token = get("GRID_TOKEN")
		if c.Token == "" || c.Token == "grid-development-only-change-me" {
			data, err := os.ReadFile(filepath.Join(c.TLSDir, "operator.token"))
			if err != nil {
				return c, errors.New("configure operator token or run grid-cert init")
			}
			c.Token = strings.TrimSpace(string(data))
		}
		if len(c.Token) < 16 || strings.IndexFunc(c.Token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
			return c, errors.New("set GRID_TOKEN (16+ printable characters)")
		}
	}
	switch role {
	case "controller":
		c.CheckpointRetention = 24 * time.Hour
		if v := get("GRID_CHECKPOINT_RETENTION"); v != "" {
			c.CheckpointRetention, _ = time.ParseDuration(v)
			if c.CheckpointRetention < time.Minute || c.CheckpointRetention > 30*24*time.Hour {
				return c, errors.New("GRID_CHECKPOINT_RETENTION must be 1m..720h")
			}
		}
		c.Health = execution.DefaultHealth()
		if v := get("GRID_HEARTBEAT_INTERVAL"); v != "" {
			c.Health.Interval, _ = time.ParseDuration(v)
		}
		if v := get("GRID_HEARTBEAT_SUSPECT_AFTER"); v != "" {
			c.Health.SuspectAfter, _ = strconv.Atoi(v)
		}
		if v := get("GRID_HEARTBEAT_OFFLINE_AFTER"); v != "" {
			c.Health.OfflineAfter, _ = strconv.Atoi(v)
		}
		if !c.Health.Valid() {
			return c, errors.New("invalid GRID_HEARTBEAT settings: whole seconds 1..60, 2 <= suspect < offline <= 60")
		}
		var scheduleErr error
		c.Scheduling, scheduleErr = readScheduling(get)
		if scheduleErr != nil {
			return c, scheduleErr
		}
		if get("GRID_OBJECT_ADDR") != "" || get("GRID_OBJECT_ACCESS") != "" || get("GRID_OBJECT_SECRET") != "" || get("GRID_OBJECT_BUCKET") != "" {
			var err error
			c.Objects, err = readObjects(get)
			if err != nil {
				return c, err
			}
		}
		var err error
		c.ArtifactQuota, err = byteLimit(get("GRID_ARTIFACT_QUOTA_BYTES"), artifact.DefaultQuota, 1<<40)
		if err != nil || c.ArtifactQuota < 1 {
			return c, errors.New("invalid GRID_ARTIFACT_QUOTA_BYTES")
		}
		c.ArtifactRetention = artifact.DefaultRetention
		if v := get("GRID_ARTIFACT_RETENTION"); v != "" {
			c.ArtifactRetention, err = time.ParseDuration(v)
			if err != nil || c.ArtifactRetention < time.Minute || c.ArtifactRetention > 30*24*time.Hour {
				return c, errors.New("GRID_ARTIFACT_RETENTION must be 1m..720h")
			}
		}
		c.DatasetMaxFile, err = byteLimit(get("GRID_DATASET_MAX_FILE_BYTES"), 64<<20, 1<<30)
		if err != nil {
			return c, errors.New("invalid GRID_DATASET_MAX_FILE_BYTES")
		}
		c.DatasetQuota, err = byteLimit(get("GRID_DATASET_QUOTA_BYTES"), 2<<30, 1<<40)
		if err != nil || c.DatasetQuota < c.DatasetMaxFile {
			return c, errors.New("invalid GRID_DATASET_QUOTA_BYTES")
		}
		c.Database, c.Redis = get("GRID_DATABASE_URL"), get("GRID_REDIS_ADDR")
		c.HTTP = get("GRID_HTTP_ADDR")
		if c.HTTP == "" {
			c.HTTP = "127.0.0.1:55052"
		}
		c.ShutdownTimeout = 12 * time.Second
		if v := get("GRID_SHUTDOWN_TIMEOUT"); v != "" {
			c.ShutdownTimeout, _ = time.ParseDuration(v)
		}
		if c.ShutdownTimeout < time.Second || c.ShutdownTimeout > time.Minute {
			return c, errors.New("GRID_SHUTDOWN_TIMEOUT must be 1s..1m")
		}
		switch get("GRID_LAN_WORKERS") {
		case "", "false":
		case "true":
			c.LANWorkers = true
		default:
			return c, errors.New("GRID_LAN_WORKERS must be true or false")
		}
		switch get("GRID_TAILSCALE_WORKERS") {
		case "", "false":
		case "true":
			c.TailscaleWorkers = true
		default:
			return c, errors.New("GRID_TAILSCALE_WORKERS must be true or false")
		}
		if c.LANWorkers && c.TailscaleWorkers {
			return c, errors.New("select either LAN or Tailscale worker mode")
		}
		if !validAddress(c.HTTP, true) || c.HTTP == c.RPC {
			return c, errors.New("use a separate loopback GRID_HTTP_ADDR")
		}
		rpcHost, _, _ := net.SplitHostPort(c.RPC)
		if !c.AllowsWorkerBind(rpcHost) {
			return c, errors.New("GRID_RPC_ADDR must match the selected loopback, LAN or Tailscale worker mode")
		}
		if c.Redis != "" && !validAddress(c.Redis, false) {
			return c, errors.New("invalid GRID_REDIS_ADDR")
		}
		u, err := url.Parse(c.Database)
		if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" || len(u.Path) < 2 {
			return c, errors.New("invalid GRID_DATABASE_URL")
		}
		c.LeaseSeconds, _ = strconv.Atoi(get("GRID_LEASE_SECONDS"))
		if c.Database == "" || c.LeaseSeconds < 5 || c.LeaseSeconds > 3600 {
			return c, errors.New("set GRID_DATABASE_URL and GRID_LEASE_SECONDS (5..3600)")
		}
	case "worker":
		var powerErr error
		c.Power, powerErr = readPower(get)
		if powerErr != nil {
			return c, powerErr
		}
		cpu, e1 := strconv.ParseUint(get("GRID_CPU_SLOTS"), 10, 32)
		mem, e2 := strconv.ParseUint(get("GRID_MEMORY_MIB"), 10, 32)
		c.Offer = scheduler.Offer{WorkerID: get("GRID_WORKER_ID"), CPU: uint32(cpu), MemoryMiB: uint32(mem)}
		if e1 != nil || e2 != nil || cpu < 1 || cpu > 1024 || mem < 64 || mem > 4096 {
			return c, errors.New("worker limits require GRID_CPU_SLOTS (1..1024) and GRID_MEMORY_MIB (64..4096)")
		}
		if c.Offer.WorkerID != "" && !scheduler.ValidID(c.Offer.WorkerID) {
			return c, errors.New("invalid GRID_WORKER_ID")
		}
		c.WorkerStateDir = get("GRID_WORKER_STATE_DIR")
		c.ExecutionImageID = get("GRID_EXECUTION_IMAGE_ID")
		c.ExecutionTimeout = 45 * time.Second
		if v := get("GRID_EXECUTION_TIMEOUT"); v != "" {
			duration, err := time.ParseDuration(v)
			if err != nil || duration < time.Second || duration > time.Hour {
				return c, errors.New("GRID_EXECUTION_TIMEOUT must be 1s..1h")
			}
			c.ExecutionTimeout = duration
		}
		c.MaxConcurrentTasks = 1
		c.TelemetryInterval = time.Minute
		if value := get("GRID_TELEMETRY_INTERVAL"); value != "" {
			interval, err := time.ParseDuration(value)
			if err != nil || interval < 15*time.Second || interval > time.Hour {
				return c, errors.New("GRID_TELEMETRY_INTERVAL must be 15s..1h")
			}
			c.TelemetryInterval = interval
		}
		if value := get("GRID_MAX_CONCURRENT_TASKS"); value != "" {
			limit, err := strconv.Atoi(value)
			if err != nil || limit < 1 || limit > 1024 {
				return c, errors.New("GRID_MAX_CONCURRENT_TASKS must be 1..1024")
			}
			c.MaxConcurrentTasks = limit
		}
	case "demo":
		var err error
		c.Objects, err = readObjects(get)
		if err != nil {
			return c, err
		}
	case "cli":
	default:
		return c, fmt.Errorf("unknown component %q", role)
	}
	if role == "controller" || role == "worker" {
		key := "GRID_CONTROLLER_PROJECT"
		if role == "worker" {
			key = "GRID_WORKER_PROJECT"
		}
		if path := get(key); path != "" {
			pkg, err := project.Load(path, get("GRID_PROJECT_SIGNER"))
			if err != nil {
				return c, err
			}
			if role == "controller" && c.Objects.Address == "" {
				return c, errors.New("project requires configured dataset storage")
			}
			host, _, _ := net.SplitHostPort(c.RPC)
			if role == "worker" && !validAddress(c.RPC, true) && !PrivateIPv4(host) && !tailnet.IPv4(host) {
				return c, errors.New("project requires loopback or a private IPv4 controller")
			}
			if role == "worker" && (!pkg.Allows(c.Offer.WorkerID) || c.ExecutionImageID != pkg.Image()) {
				return c, errors.New("project requires an approved GRID_WORKER_ID and matching GRID_EXECUTION_IMAGE_ID")
			}
			c.Project = pkg
		}
	}
	if role == "controller" || role == "worker" {
		key := "GRID_CONTROLLER_PYTHON_APPROVAL"
		if role == "worker" {
			key = "GRID_WORKER_PYTHON_APPROVAL"
		}
		if path := get(key); path != "" {
			approval, err := pythonjob.Load(path)
			if err != nil {
				return c, err
			}
			if role == "controller" && c.Objects.Address == "" {
				return c, errors.New("Python approval requires dataset storage")
			}
			if role == "worker" {
				host, _, _ := net.SplitHostPort(c.RPC)
				c.PythonBundle = get("GRID_WORKER_PYTHON_BUNDLE")
				if c.Project != nil || !approval.Placement.Local() || !approval.Allows(c.Offer.WorkerID) || c.ExecutionImageID == "" ||
					c.PythonBundle == "" || int(c.Offer.MemoryMiB) < approval.RAM ||
					!validAddress(c.RPC, true) && !PrivateIPv4(host) && !tailnet.IPv4(host) {
					return c, errors.New("Python approval requires matching worker identity, resource limits, local bundle, dataset executor and private controller")
				}
			}
			c.PythonApproval = approval
		}
		nativeKey := "GRID_CONTROLLER_NATIVE_APPROVAL"
		if role == "worker" {
			nativeKey = "GRID_WORKER_NATIVE_APPROVAL"
		}
		if path := get(nativeKey); path != "" {
			approval, err := nativejob.Load(path)
			if err != nil {
				return c, err
			}
			if role == "worker" {
				host, _, _ := net.SplitHostPort(c.RPC)
				c.NativeBundle = get("GRID_WORKER_NATIVE_BUNDLE")
				if c.Project != nil || c.PythonApproval != nil || !approval.Placement.Local() || !approval.Allows(c.Offer.WorkerID) || c.ExecutionImageID == "" ||
					c.NativeBundle == "" || int(c.Offer.MemoryMiB) < approval.RAM ||
					!validAddress(c.RPC, true) && !PrivateIPv4(host) && !tailnet.IPv4(host) {
					return c, errors.New("native approval requires matching worker identity, resource limits, local bundle, dataset executor and private controller")
				}
			}
			c.NativeApproval = approval
		}
		javaKey := "GRID_CONTROLLER_JAVA_APPROVAL"
		if role == "worker" {
			javaKey = "GRID_WORKER_JAVA_APPROVAL"
		}
		if path := get(javaKey); path != "" {
			approval, err := javajob.Load(path)
			if err != nil {
				return c, err
			}
			if role == "worker" {
				host, _, _ := net.SplitHostPort(c.RPC)
				c.JavaBundle = get("GRID_WORKER_JAVA_BUNDLE")
				if c.Project != nil || c.PythonApproval != nil || c.NativeApproval != nil || !approval.Placement.Local() || !approval.Allows(c.Offer.WorkerID) ||
					c.ExecutionImageID == "" || c.JavaBundle == "" || int(c.Offer.MemoryMiB) < approval.RAM ||
					!validAddress(c.RPC, true) && !PrivateIPv4(host) && !tailnet.IPv4(host) {
					return c, errors.New("Java approval requires matching worker identity, resource limits, local bundle, dataset executor and private controller")
				}
			}
			c.JavaApproval = approval
		}
		if err := c.readRuntimeProfiles(get, role == "controller"); err != nil {
			return c, err
		}
		matching := func(kind runtimeprofile.Kind, image string) bool {
			profile, ok := c.RuntimeProfiles.Find(kind)
			return ok && profile.ImageID == image && (role == "controller" || c.RuntimeCacheBytes > 0)
		}
		if c.PythonApproval != nil && !matching(runtimeprofile.Python, c.PythonApproval.Image) ||
			c.NativeApproval != nil && !matching(c.NativeApproval.Compiler, c.NativeApproval.Image) ||
			c.JavaApproval != nil && !matching(runtimeprofile.Java, c.JavaApproval.Image) {
			return c, errors.New("approved projects require matching runtime registry pins and a nonzero worker cache budget")
		}
		buildKey := "GRID_CONTROLLER_BUILD_APPROVAL"
		if role == "worker" {
			buildKey = "GRID_WORKER_BUILD_APPROVAL"
		}
		if path := get(buildKey); path != "" {
			a, err := buildjob.Load(path)
			if err != nil {
				return c, err
			}
			p, ok := c.RuntimeProfiles.Find(a.Profile)
			if !ok || p.ImageID != a.Image {
				return c, errors.New("build approval requires the matching profile and image in the local runtime registry")
			}
			if role == "worker" {
				host, _, _ := net.SplitHostPort(c.RPC)
				c.BuildBundle = get("GRID_WORKER_BUILD_BUNDLE")
				if c.RuntimeCacheBytes == 0 || c.Project != nil || c.PythonApproval != nil || c.NativeApproval != nil || c.JavaApproval != nil ||
					!a.Placement.Local() || !a.Allows(c.Offer.WorkerID) || c.ExecutionImageID == "" || c.BuildBundle == "" || int(c.Offer.MemoryMiB) < a.RAM ||
					!validAddress(c.RPC, true) && !PrivateIPv4(host) && !tailnet.IPv4(host) {
					return c, errors.New("build approval requires one matching private worker, local bundle, resource limits, approved runtime registry, cache and dataset executor")
				}
			}
			c.BuildApproval = a
		}
		key = "GRID_CONTROLLER_VIDEO_APPROVAL"
		if role == "worker" {
			key = "GRID_WORKER_VIDEO_APPROVAL"
		}
		if path := get(key); path != "" {
			a, err := videojob.Load(path)
			if err != nil {
				return c, err
			}
			p, ok := c.RuntimeProfiles.Find(runtimeprofile.FFmpeg)
			if !ok || p.ImageID != a.Image {
				return c, errors.New("video approval requires a matching FFmpeg registry pin")
			}
			if role == "controller" && c.Objects.Address == "" {
				return c, errors.New("video requires configured object storage")
			}
			if role == "worker" {
				host, _, _ := net.SplitHostPort(c.RPC)
				if c.RuntimeCacheBytes == 0 || c.Project != nil || c.PythonApproval != nil || c.NativeApproval != nil || c.JavaApproval != nil || c.BuildApproval != nil ||
					!a.Placement.Local() || !a.Allows(c.Offer.WorkerID) || c.ExecutionImageID == "" || int(c.Offer.MemoryMiB) < a.RAM || !validAddress(c.RPC, true) && !PrivateIPv4(host) && !tailnet.IPv4(host) {
					return c, errors.New("video requires one approved private worker, dataset executor, cache and matching resource limits")
				}
			}
			c.VideoApproval = a
		}
		key = "GRID_CONTROLLER_SCIENTIFIC_APPROVAL"
		if role == "worker" {
			key = "GRID_WORKER_SCIENTIFIC_APPROVAL"
		}
		if path := get(key); path != "" {
			a, err := sciencejob.Load(path)
			if err != nil {
				return c, err
			}
			p, ok := c.RuntimeProfiles.Find(runtimeprofile.Scientific)
			if !ok || p.ImageID != a.Image {
				return c, errors.New("scientific approval requires a matching scientific registry pin")
			}
			if role == "worker" {
				host, _, _ := net.SplitHostPort(c.RPC)
				if c.RuntimeCacheBytes == 0 || c.Project != nil || c.PythonApproval != nil || c.NativeApproval != nil || c.JavaApproval != nil || c.BuildApproval != nil || c.VideoApproval != nil ||
					!a.Placement.Local() || !a.Allows(c.Offer.WorkerID) || c.ExecutionImageID == "" || int(c.Offer.MemoryMiB) < a.RAM || !validAddress(c.RPC, true) && !PrivateIPv4(host) && !tailnet.IPv4(host) {
					return c, errors.New("scientific approval requires one private worker, matching limits, dataset executor and cache")
				}
			}
			if role == "worker" {
				c.ScientificGPU = get("GRID_WORKER_SCIENTIFIC_GPU")
				if a.Device == "cuda" && !renderjob.GPUDevice(c.ScientificGPU) || a.Device != "cuda" && c.ScientificGPU != "" {
					return c, errors.New("CUDA scientific approval requires one locally selected NVIDIA GPU UUID")
				}
			}
			c.ScientificApproval = a
		}
		if err := c.readRender(get, role); err != nil {
			return c, err
		}
	}
	return c, nil
}

func (c *Config) readRender(get func(string) string, role string) error {
	key := "GRID_CONTROLLER_RENDER_APPROVAL"
	if role == "worker" {
		key = "GRID_WORKER_RENDER_APPROVAL"
	}
	path := get(key)
	if path == "" {
		return nil
	}
	approval, err := renderjob.Load(path)
	if err != nil {
		return err
	}
	profile, ok := c.RuntimeProfiles.Find(runtimeprofile.Blender)
	if !ok || profile.ImageID != approval.Image {
		return errors.New("render approval requires the matching Blender registry pin")
	}
	if role == "worker" {
		c.RenderGPU = get("GRID_WORKER_RENDER_GPU")
		c.RenderScene = get("GRID_WORKER_RENDER_SCENE")
		if (approval.Scene != renderjob.Scene) != (c.RenderScene != "") {
			return errors.New("approved .blend requires a matching worker-local scene path")
		}
		host, _, _ := net.SplitHostPort(c.RPC)
		if c.RuntimeCacheBytes == 0 || c.Project != nil || c.PythonApproval != nil || c.NativeApproval != nil || c.JavaApproval != nil ||
			c.BuildApproval != nil || c.VideoApproval != nil || c.ScientificApproval != nil || !approval.Placement.Local() || !approval.Allows(c.Offer.WorkerID) ||
			c.ExecutionImageID == "" || int(c.Offer.MemoryMiB) < approval.RAM || !validAddress(c.RPC, true) && !PrivateIPv4(host) && !tailnet.IPv4(host) {
			return errors.New("render approval requires one matching private worker, dataset executor, runtime cache and resource limits")
		}
		if approval.Device == "cuda" && !renderjob.GPUDevice(c.RenderGPU) || approval.Device != "cuda" && c.RenderGPU != "" {
			return errors.New("CUDA render approval requires one locally selected NVIDIA GPU UUID")
		}
	}
	c.RenderApproval = approval
	return nil
}

func (c *Config) readRuntimeProfiles(get func(string) string, controller bool) error {
	key := "GRID_WORKER_RUNTIME_REGISTRY"
	if controller {
		key = "GRID_CONTROLLER_RUNTIME_REGISTRY"
	}
	registry, err := runtimeprofile.LoadRegistry(get(key))
	if err != nil {
		return err
	}
	c.RuntimeProfiles = registry
	if controller {
		return nil
	}
	if raw := get("GRID_RUNTIME_CACHE_BYTES"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 || n > runtimeprofile.MaxBytes {
			return errors.New("GRID_RUNTIME_CACHE_BYTES must be in 0..68719476736")
		}
		c.RuntimeCacheBytes = n
	}
	return nil
}

const RPCTimeout = 5 * time.Second

func (c Config) RemoteWorkers() bool {
	return c.LANWorkers || c.TailscaleWorkers
}

func (c Config) AllowsWorkerBind(host string) bool {
	switch {
	case c.TailscaleWorkers:
		return tailnet.IPv4(host)
	case c.LANWorkers:
		return PrivateIPv4(host)
	default:
		return validAddress(c.RPC, true)
	}
}

// WorkerEndpoint excludes public addresses and resolver-controlled targets.
func WorkerEndpoint(addr string) bool {
	host, _, _ := net.SplitHostPort(addr)
	return validAddress(addr, false) && (validAddress(addr, true) || PrivateIPv4(host) || tailnet.IPv4(host))
}

// PrivateIPv4 accepts literal RFC 1918 addresses only.
func PrivateIPv4(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && !strings.Contains(host, ":") && ip.To4() != nil && ip.IsPrivate()
}

func readObjects(get func(string) string) (Objects, error) {
	tls, err := strconv.ParseBool(get("GRID_OBJECT_TLS"))
	objects := Objects{get("GRID_OBJECT_ADDR"), get("GRID_OBJECT_ACCESS"), get("GRID_OBJECT_SECRET"), get("GRID_OBJECT_BUCKET"), tls}
	if err != nil || objects.Address == "" || objects.Access == "" || objects.Secret == "" || objects.Bucket == "" {
		return Objects{}, errors.New("invalid GRID_OBJECT_* configuration")
	}
	if !objects.Secure && !validAddress(objects.Address, true) && objects.Address != "localhost" && !net.ParseIP(strings.Trim(objects.Address, "[]")).IsLoopback() {
		return Objects{}, errors.New("GRID_OBJECT_TLS is required outside loopback")
	}
	return objects, nil
}

func byteLimit(value string, fallback, maximum int64) (int64, error) {
	if value == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 1 || n > maximum {
		return 0, errors.New("byte limit out of range")
	}
	return n, nil
}

func validAddress(addr string, local bool) bool {
	host, p, err := net.SplitHostPort(addr)
	port, e := strconv.ParseUint(p, 10, 16)
	if err != nil || e != nil || port == 0 || host == "" || strings.ContainsAny(host, " /\t\n") {
		return false
	}
	return !local || host == "localhost" || net.ParseIP(host).IsLoopback()
}
