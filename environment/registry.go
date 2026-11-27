package environment

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"time"

	"github.com/dumbmachine/fabricate/requestlog"
)

// RunFile is written into a run's request-log directory while its services are
// up, so another process (fab timeline apply) can find the live run without
// asking for ports. It holds the run's random service tokens, so it is 0600
// and removed when the run closes.
const RunFile = "run.json"

type RunService struct {
	Resource string `json:"resource"`
	URL      string `json:"url"`
	Token    string `json:"token"`
}

type RunRecord struct {
	Environment string                `json:"environment"`
	RunID       string                `json:"runId"`
	PID         int                   `json:"pid"`
	StartedAt   time.Time             `json:"startedAt"`
	Dir         string                `json:"-"`
	Services    map[string]RunService `json:"services"`
}

// Record describes this runtime for the run registry.
func (r *Runtime) Record() RunRecord {
	record := RunRecord{
		Environment: r.Requests.Environment, RunID: r.Requests.RunID, PID: os.Getpid(),
		StartedAt: time.Now().UTC(), Dir: filepath.Dir(r.Requests.Path()),
		Services: map[string]RunService{},
	}
	for name, service := range r.Services {
		record.Services[name] = RunService{Resource: service.Resource.Descriptor().ID, URL: service.URL, Token: service.Token}
	}
	return record
}

func (r *Runtime) registerRun() error {
	if r.Requests == nil {
		return nil
	}
	record := r.Record()
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(record.Dir, RunFile)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return fmt.Errorf("environment: register run: %w", err)
	}
	return nil
}

func (r *Runtime) unregisterRun() {
	if r.Requests == nil {
		return
	}
	_ = os.Remove(filepath.Join(filepath.Dir(r.Requests.Path()), RunFile))
}

// FindRun returns a live run of an environment: the one named by runID, or the
// newest. A record whose process is gone is stale and ignored.
func FindRun(environmentName, runID string) (RunRecord, error) {
	root, err := requestlog.Root()
	if err != nil {
		return RunRecord{}, err
	}
	base := filepath.Join(root, environmentName)
	entries, err := os.ReadDir(base)
	if err != nil {
		return RunRecord{}, fmt.Errorf("no running environment %q (start one with: fab run %s)", environmentName, environmentName)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && (runID == "" || entry.Name() == runID) {
			names = append(names, entry.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(base, name, RunFile))
		if err != nil {
			continue
		}
		var record RunRecord
		if json.Unmarshal(raw, &record) != nil || !processAlive(record.PID) {
			continue
		}
		record.Dir = filepath.Join(base, name)
		return record, nil
	}
	if runID != "" {
		return RunRecord{}, fmt.Errorf("run %q of environment %q is not running", runID, environmentName)
	}
	return RunRecord{}, fmt.Errorf("no running environment %q (start one with: fab run %s)", environmentName, environmentName)
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
