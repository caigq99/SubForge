package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/caigq99/SubForge/internal/api"
	"github.com/caigq99/SubForge/internal/build"
	"github.com/caigq99/SubForge/internal/storage"
)

const samples = 30

type metric struct {
	P50MS     float64 `json:"p50_ms,omitempty"`
	P95MS     float64 `json:"p95_ms,omitempty"`
	ValueMiB  float64 `json:"value_mib,omitempty"`
	Errors    int     `json:"errors"`
	Threshold float64 `json:"threshold"`
	Unit      string  `json:"unit"`
	Passed    bool    `json:"passed"`
}

type report struct {
	SchemaVersion   string            `json:"schema_version"`
	StartedAt       string            `json:"started_at"`
	Commit          string            `json:"commit"`
	GoVersion       string            `json:"go_version"`
	OS              string            `json:"os"`
	Arch            string            `json:"arch"`
	CPUCount        int               `json:"cpu_count"`
	CPUAffinity     string            `json:"cpu_affinity"`
	GoMaxProcs      int               `json:"gomaxprocs"`
	GoMemLimit      string            `json:"go_mem_limit"`
	CPUQuota        string            `json:"cpu_quota"`
	MemoryTotalMiB  int64             `json:"memory_total_mib"`
	MemoryLimitMiB  int64             `json:"memory_limit_mib"`
	Target          string            `json:"target"`
	EnvironmentNote string            `json:"environment_note"`
	Metrics         map[string]metric `json:"metrics"`
	Passed          bool              `json:"passed"`
}

func main() {
	output := flag.String("output", "perf-report.json", "JSON report path")
	flag.Parse()
	started := time.Now().UTC()
	r := report{SchemaVersion: "1", StartedAt: started.Format(time.RFC3339Nano), GoVersion: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH, CPUCount: runtime.NumCPU(), CPUAffinity: cpuAffinity(), GoMaxProcs: runtime.GOMAXPROCS(0), GoMemLimit: os.Getenv("GOMEMLIMIT"), CPUQuota: readCPUQuota(), MemoryTotalMiB: totalMemoryMiB(), MemoryLimitMiB: memoryLimitMiB(), Target: "2 vCPU / 2 GiB", EnvironmentNote: "local/CI detected limits are recorded; CPU affinity and GOMEMLIMIT do not imply a 2 GiB host limit", Metrics: map[string]metric{}}
	r.Commit = gitOutput("rev-parse", "HEAD")
	if err := run("npm", "--prefix", "web", "run", "build"); err != nil {
		fatal(err)
	}
	tmp, err := os.MkdirTemp("", "subforge-perf-*")
	if err != nil {
		fatal(err)
	}
	defer os.RemoveAll(tmp)
	binary := filepath.Join(tmp, "subforge")
	if err := run("go", "build", "-o", binary, "./cmd/subforge"); err != nil {
		fatal(err)
	}

	startup, err := startupSamples(binary, tmp)
	if err != nil {
		fatal(err)
	}
	r.Metrics["cold_start"] = latencyMetric(startup, 500, 0)
	idle, err := idleRSS(binary, tmp)
	if err != nil {
		fatal(err)
	}
	r.Metrics["idle_rss"] = metric{ValueMiB: idle, Unit: "MiB", Threshold: 80, Passed: idle <= 80}

	db, collectionID, err := seed(filepath.Join(tmp, "seed.db"))
	if err != nil {
		fatal(err)
	}
	defer db.Close()
	builder := build.New(db)
	fixture, err := builder.Preview(context.Background(), collectionID, nil)
	if err != nil {
		fatal(err)
	}
	if len(fixture.Nodes) != 1000 {
		fatal(fmt.Errorf("performance fixture has %d nodes, want 1000", len(fixture.Nodes)))
	}
	buildTimes := make([]float64, samples)
	for i := range buildTimes {
		begin := time.Now()
		if err := builder.Build(context.Background(), collectionID); err != nil {
			fatal(err)
		}
		buildTimes[i] = float64(time.Since(begin).Microseconds()) / 1000
	}
	r.Metrics["collection_build_1000_nodes"] = latencyMetric(buildTimes, 1000, 0)

	if _, err := storage.GetCurrentSnapshot(context.Background(), db, collectionID, storage.SnapshotProducerClash); err != nil {
		fatal(err)
	}
	server := httptest.NewServer(api.NewHandlerWithDeps("perf", nil, db))
	defer server.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	hitTimes, hitErrors := requests(client, server.URL+fmt.Sprintf("/api/collections/%d/output/clash", collectionID), samples)
	r.Metrics["snapshot_hit_get"] = latencyMetric(hitTimes, 100, hitErrors)
	concurrentTimes, concurrentErrors := concurrentRequests(client, server.URL+fmt.Sprintf("/api/collections/%d/output/clash", collectionID), 20, 10)
	r.Metrics["concurrent_20_get"] = latencyMetric(concurrentTimes, 250, concurrentErrors)

	r.Passed = true
	for _, m := range r.Metrics {
		if !m.Passed {
			r.Passed = false
		}
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(*output, data, 0o644); err != nil {
		fatal(err)
	}
	fmt.Println(string(data))
	if !r.Passed {
		os.Exit(1)
	}
}

func seed(path string) (*sql.DB, int64, error) {
	db, err := storage.Open(path)
	if err != nil {
		return nil, 0, err
	}
	if err = storage.Migrate(context.Background(), db, storage.DefaultMigrations); err != nil {
		db.Close()
		return nil, 0, err
	}
	var b strings.Builder
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&b, "ss://YWVzLTI1Ni1nY206Zml4dHVyZS1vbmx5@node-%04d.example.invalid:8388#fixture-%04d\n", i, i)
	}
	content := base64.StdEncoding.EncodeToString([]byte(b.String()))
	file, err := storage.CreateFile(context.Background(), db, storage.File{Name: "perf-fixture", Content: content})
	if err != nil {
		db.Close()
		return nil, 0, err
	}
	collection, err := storage.CreateCollection(context.Background(), db, storage.Collection{Name: "perf-fixture", Config: json.RawMessage(`{}`), Sources: []storage.CollectionSource{{Type: "file", FileID: &file.ID}}})
	if err != nil {
		db.Close()
		return nil, 0, err
	}
	return db, collection.ID, nil
}

func startupSamples(binary, root string) ([]float64, error) {
	values := make([]float64, 20)
	for i := range values {
		port, err := freePort()
		if err != nil {
			return nil, err
		}
		dir := filepath.Join(root, "cold-"+strconv.Itoa(i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			return nil, err
		}
		cmd := exec.Command(binary)
		cmd.Env = append(os.Environ(), "SUBFORGE_LISTEN=127.0.0.1:"+strconv.Itoa(port), "SUBFORGE_DATA_DIR="+dir, "SUBFORGE_COOKIE_SECURE=false", "SUBFORGE_LOG_LEVEL=error", "SUBFORGE_ADMIN_PASSWORD=benchmark-only-password")
		begin := time.Now()
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		client := &http.Client{Timeout: 100 * time.Millisecond}
		deadline := time.Now().Add(5 * time.Second)
		ready := false
		for time.Now().Before(deadline) {
			response, e := client.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", port))
			if e == nil {
				response.Body.Close()
				if response.StatusCode == 200 {
					ready = true
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
		values[i] = float64(time.Since(begin).Microseconds()) / 1000
		_ = cmd.Process.Signal(os.Interrupt)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
		if !ready {
			return nil, errors.New("cold-start health check timed out")
		}
	}
	return values, nil
}

func idleRSS(binary, root string) (float64, error) {
	port, err := freePort()
	if err != nil {
		return 0, err
	}
	dir := filepath.Join(root, "rss")
	_ = os.Mkdir(dir, 0o755)
	cmd := exec.Command(binary)
	cmd.Env = append(os.Environ(), "SUBFORGE_LISTEN=127.0.0.1:"+strconv.Itoa(port), "SUBFORGE_DATA_DIR="+dir, "SUBFORGE_COOKIE_SECURE=false", "SUBFORGE_LOG_LEVEL=error", "SUBFORGE_ADMIN_PASSWORD=benchmark-only-password")
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	client := &http.Client{Timeout: time.Second}
	deadline := time.Now().Add(5 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		response, e := client.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", port))
		if e == nil {
			response.Body.Close()
			if response.StatusCode == 200 {
				ready = true
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !ready {
		return 0, errors.New("RSS health check timed out")
	}
	time.Sleep(500 * time.Millisecond)
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", cmd.Process.Pid))
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			kb, _ := strconv.ParseFloat(fields[1], 64)
			return kb / 1024, nil
		}
	}
	return 0, errors.New("VmRSS not found")
}

func requests(client *http.Client, url string, n int) ([]float64, int) {
	out := make([]float64, 0, n)
	errors := 0
	for i := 0; i < n; i++ {
		begin := time.Now()
		res, err := client.Get(url)
		out = append(out, float64(time.Since(begin).Microseconds())/1000)
		if err != nil {
			errors++
			continue
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			errors++
		}
	}
	return out, errors
}
func concurrentRequests(client *http.Client, url string, workers, rounds int) ([]float64, int) {
	out := make([]float64, 0, workers*rounds)
	errs := 0
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			values, e := requests(client, url, rounds)
			mu.Lock()
			out = append(out, values...)
			errs += e
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out, errs
}
func latencyMetric(v []float64, threshold float64, errs int) metric {
	sort.Float64s(v)
	if len(v) == 0 {
		return metric{Errors: errs, Threshold: threshold, Unit: "ms"}
	}
	p := func(q float64) float64 {
		idx := int(math.Ceil(q*float64(len(v)))) - 1
		if idx < 0 {
			idx = 0
		}
		return v[idx]
	}
	p50, p95 := p(.50), p(.95)
	return metric{P50MS: p50, P95MS: p95, Errors: errs, Threshold: threshold, Unit: "ms", Passed: p95 <= threshold && errs == 0}
}
func freePort() (int, error) {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		return 0, e
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}
func run(name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c.Run()
}
func gitOutput(args ...string) string {
	b, e := exec.Command("git", args...).Output()
	if e != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(b))
}
func totalMemoryMiB() int64 {
	b, _ := os.ReadFile("/proc/meminfo")
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "MemTotal:") {
			f := strings.Fields(line)
			v, _ := strconv.ParseInt(f[1], 10, 64)
			return v / 1024
		}
	}
	return 0
}
func memoryLimitMiB() int64 {
	b, e := os.ReadFile("/sys/fs/cgroup/memory.max")
	if e == nil && strings.TrimSpace(string(b)) != "max" {
		v, _ := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		return v / 1024 / 1024
	}
	return 0
}
func readCPUQuota() string {
	b, e := os.ReadFile("/sys/fs/cgroup/cpu.max")
	if e == nil {
		return strings.TrimSpace(string(b))
	}
	return "unavailable"
}
func fatal(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }

func cpuAffinity() string {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return "unavailable"
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "Cpus_allowed_list:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "Cpus_allowed_list:"))
		}
	}
	return "unavailable"
}
