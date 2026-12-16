package machine

// GPU memory, read by the OS tool where there is one: NVIDIA's
// nvidia-smi, the one program this adapter runs (R8). A machine with no
// such tool, or one whose output does not read, says GPU memory is unread,
// never 0 (R5): macOS's unified memory is the memory Read already gives.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// nvidiaSMI is the GPU tool this adapter runs, and gpuQuery what it asks:
// each GPU's total and free memory, in MiB, one line a GPU.
const nvidiaSMI = "nvidia-smi"

var gpuQuery = []string{"--query-gpu=memory.total,memory.free", "--format=csv,noheader,nounits"}

// gpuTimeout bounds one read: nvidia-smi answers in well under a second.
const gpuTimeout = 10 * time.Second

// gpuMaxOutput is the most read back of one read: a line a GPU.
const gpuMaxOutput = 64 << 10

// GPU is the machine's GPU memory now, or unread and why.
func GPU(ctx context.Context) spec.GPUMemory {
	path, err := smiPath()
	if err != nil {
		return spec.GPUMemory{Unread: err.Error()}
	}
	runcost.Started(runcost.Name(path))
	defer runcost.Trace("nvidia-smi")()
	r, err := gp.Run(ctx, gp.Cmd{
		Path: path, Args: gpuQuery,
		Env:     os.Environ(), //nolint:forbidigo // cli.config.3: nvidia-smi is handed this process's environment, as it was through os/exec (CUDA's own variables)
		Timeout: gpuTimeout, MaxOutput: gpuMaxOutput,
	})
	switch {
	case err != nil:
		return spec.GPUMemory{Unread: fmt.Sprintf("%s: %v", nvidiaSMI, err)}
	case r.Code != 0:
		msg := strings.TrimSpace(string(r.Stderr))
		if msg == "" {
			msg = fmt.Sprintf("exit status %d", r.Code)
		}
		return spec.GPUMemory{Unread: fmt.Sprintf("%s: %s", nvidiaSMI, msg)}
	}
	return parseGPU(r.Stdout)
}

// smiPath is the nvidia-smi to run: SKEIN_NVIDIA_SMI when it is set, an
// absolute path, or nvidia-smi on PATH. Under go test only SKEIN_NVIDIA_SMI
// runs, so a test never reads the machine's GPU.
func smiPath() (string, error) {
	if p := os.Getenv("SKEIN_NVIDIA_SMI"); p != "" {
		if !filepath.IsAbs(p) {
			return "", fmt.Errorf("SKEIN_NVIDIA_SMI=%q is not an absolute path", p)
		}
		return p, nil
	}
	if testing.Testing() {
		return "", errors.New("under go test, the GPU tool runs only as SKEIN_NVIDIA_SMI names it")
	}
	p, err := exec.LookPath(nvidiaSMI)
	if err != nil {
		return "", fmt.Errorf("no GPU tool: %s is not on PATH", nvidiaSMI)
	}
	return p, nil
}

// parseGPU is nvidia-smi's CSV, "total, free" in MiB a line, summed over
// the GPUs it lists. A line that does not read, or no GPU at all, is
// unread: never 0.
func parseGPU(b []byte) spec.GPUMemory {
	var total, free int64
	n := 0
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		t, f, ok := strings.Cut(line, ",")
		tm, terr := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		fm, ferr := strconv.ParseInt(strings.TrimSpace(f), 10, 64)
		if !ok || terr != nil || ferr != nil || tm < 0 || fm < 0 {
			return spec.GPUMemory{Unread: fmt.Sprintf("%s printed %q, not a GPU's total and free memory", nvidiaSMI, line)}
		}
		total += tm << 20
		free += fm << 20
		n++
	}
	if n == 0 {
		return spec.GPUMemory{Unread: nvidiaSMI + " listed no GPU"}
	}
	return spec.GPUMemory{Devices: n, Total: &total, Free: &free}
}
