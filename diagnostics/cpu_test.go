package diagnostics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCPUProfileDisabledByDefault(t *testing.T) {
	t.Setenv(CPUProfileEnvironment, "")
	t.Setenv(HeapProfileEnvironment, "")
	profile, err := StartFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if err := profile.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCPUProfileRequiresAbsoluteNewPath(t *testing.T) {
	t.Setenv(HeapProfileEnvironment, "")
	t.Setenv(CPUProfileEnvironment, "relative.pprof")
	if _, err := StartFromEnvironment(); err == nil {
		t.Fatal("relative CPU profile path was accepted")
	}

	path := filepath.Join(t.TempDir(), "existing.pprof")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(CPUProfileEnvironment, path)
	if _, err := StartFromEnvironment(); err == nil {
		t.Fatal("existing CPU profile path was overwritten")
	}
}

func TestProfileStartupFailureRemovesEarlierOutput(t *testing.T) {
	directory := t.TempDir()
	heapPath := filepath.Join(directory, "heap.pprof")
	cpuPath := filepath.Join(directory, "existing-cpu.pprof")
	if err := os.WriteFile(cpuPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(CPUProfileEnvironment, cpuPath)
	t.Setenv(HeapProfileEnvironment, heapPath)
	if _, err := StartFromEnvironment(); err == nil {
		t.Fatal("existing CPU profile path was accepted")
	}
	if _, err := os.Stat(heapPath); !os.IsNotExist(err) {
		t.Fatalf("failed startup left heap output behind: %v", err)
	}
}

func TestProfilePathValidationIsDeterministic(t *testing.T) {
	t.Setenv(CPUProfileEnvironment, "relative-cpu.pprof")
	t.Setenv(HeapProfileEnvironment, "relative-heap.pprof")
	for range 20 {
		_, err := StartFromEnvironment()
		if err == nil || !strings.Contains(err.Error(), CPUProfileEnvironment) {
			t.Fatalf("validation error = %v, want %s first", err, CPUProfileEnvironment)
		}
	}
}

func TestHeapProfileIsWritten(t *testing.T) {
	t.Setenv(CPUProfileEnvironment, "")
	path := filepath.Join(t.TempDir(), "heap.pprof")
	t.Setenv(HeapProfileEnvironment, path)
	profile, err := StartFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if err := profile.Close(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		t.Fatalf("heap profile was not written: info=%v err=%v", info, err)
	}
}

func TestProfileCloseIsIdempotent(t *testing.T) {
	t.Setenv(CPUProfileEnvironment, "")
	path := filepath.Join(t.TempDir(), "heap.pprof")
	t.Setenv(HeapProfileEnvironment, path)
	profile, err := StartFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if err := profile.Close(); err != nil {
		t.Fatal(err)
	}
	first, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := profile.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if first.Size() != second.Size() {
		t.Fatalf("second close rewrote heap profile: %d -> %d", first.Size(), second.Size())
	}
}

func TestHeapProfileWriteFailureIsReported(t *testing.T) {
	t.Setenv(CPUProfileEnvironment, "")
	t.Setenv(HeapProfileEnvironment, filepath.Join(t.TempDir(), "heap.pprof"))
	profile, err := StartFromEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	if err := profile.heapFile.Close(); err != nil {
		t.Fatal(err)
	}
	if err := profile.Close(); err == nil || !strings.Contains(err.Error(), "write heap profile") {
		t.Fatalf("Close error = %v, want heap-profile write failure", err)
	}
}
