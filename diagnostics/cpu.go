// Package diagnostics provides opt-in profiling.
package diagnostics

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
)

const (
	// CPUProfileEnvironment names the CPU profile output-path variable.
	CPUProfileEnvironment = "CLAYGO_UI_CPU_PROFILE"
	// HeapProfileEnvironment names the heap profile output-path variable.
	HeapProfileEnvironment = "CLAYGO_UI_HEAP_PROFILE"
)

// Profile manages the optional process CPU and live-heap profiles as one
// lifecycle. Close is safe to call more than once, which lets owners install a
// fallback defer and still close explicitly before tearing down workload state.
type Profile struct {
	cpuFile   *os.File
	heapFile  *os.File
	closeOnce sync.Once
	closeErr  error
}

// StartFromEnvironment starts the configured profiles.
// Output paths must be absolute and must not already exist.
func StartFromEnvironment() (*Profile, error) {
	cpuPath := strings.TrimSpace(os.Getenv(CPUProfileEnvironment))
	heapPath := strings.TrimSpace(os.Getenv(HeapProfileEnvironment))
	if cpuPath == "" && heapPath == "" {
		return &Profile{}, nil
	}
	for _, configured := range []struct {
		environment string
		path        string
	}{
		{CPUProfileEnvironment, cpuPath},
		{HeapProfileEnvironment, heapPath},
	} {
		environment, path := configured.environment, configured.path
		if path != "" && !filepath.IsAbs(path) {
			return nil, fmt.Errorf("%s must contain an absolute path", environment)
		}
	}
	profile := &Profile{}
	if heapPath != "" {
		file, err := createProfileFile(heapPath, "heap")
		if err != nil {
			return nil, err
		}
		profile.heapFile = file
	}
	if cpuPath != "" {
		file, err := createProfileFile(cpuPath, "CPU")
		if err != nil {
			return nil, errors.Join(err, discardProfileFile(profile.heapFile, heapPath, "heap"))
		}
		if err := pprof.StartCPUProfile(file); err != nil {
			return nil, errors.Join(
				fmt.Errorf("start CPU profile: %w", err),
				discardProfileFile(file, cpuPath, "CPU"),
				discardProfileFile(profile.heapFile, heapPath, "heap"),
			)
		}
		profile.cpuFile = file
	}
	return profile, nil
}

func discardProfileFile(file *os.File, path, kind string) error {
	if file == nil {
		return nil
	}
	var result error
	if err := file.Close(); err != nil {
		result = errors.Join(result, fmt.Errorf("close incomplete %s profile: %w", kind, err))
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		result = errors.Join(result, fmt.Errorf("remove incomplete %s profile: %w", kind, err))
	}
	return result
}

// Close stops CPU profiling and then captures the live heap. Callers should
// invoke it before closing the application or services whose workload state is
// meant to appear in the heap profile.
func (p *Profile) Close() error {
	if p == nil {
		return nil
	}
	p.closeOnce.Do(func() {
		if p.cpuFile != nil {
			pprof.StopCPUProfile()
			if err := p.cpuFile.Close(); err != nil {
				p.closeErr = errors.Join(p.closeErr, fmt.Errorf("close CPU profile: %w", err))
			}
			p.cpuFile = nil
		}
		if p.heapFile != nil {
			runtime.GC()
			if err := pprof.WriteHeapProfile(p.heapFile); err != nil {
				p.closeErr = errors.Join(p.closeErr, fmt.Errorf("write heap profile: %w", err))
			}
			if err := p.heapFile.Close(); err != nil {
				p.closeErr = errors.Join(p.closeErr, fmt.Errorf("close heap profile: %w", err))
			}
			p.heapFile = nil
		}
	})
	return p.closeErr
}

func createProfileFile(path, kind string) (*os.File, error) {
	file, err := os.OpenFile(filepath.Clean(path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create %s profile: %w", kind, err)
	}
	return file, nil
}
