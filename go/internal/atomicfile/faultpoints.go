// The fault point of a build for the fault matrix (go build -tags
// faultpoints, never Zonewiki's own build): ZONE_FAULT, read once at start,
// stops a write at a step of it (fault).

//go:build faultpoints

package atomicfile

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
)

// faultAt: the process's fault point, set once at start from ZONE_FAULT
// (init); nil where the variable is not set.
var faultAt atomic.Pointer[func(step, path string) error]

// init sets faultAt from ZONE_FAULT (faultFrom); a value it can't read
// ends the start.
func init() {
	v := os.Getenv("ZONE_FAULT")
	if v == "" {
		return
	}
	stop, err := faultFrom(v)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	faultAt.Store(&stop)
}

// setFault: the fault point v says (faultFrom), for a test of this package;
// "" takes it away.
func setFault(v string) error {
	if v == "" {
		faultAt.Store(nil)
		return nil
	}
	stop, err := faultFrom(v)
	if err == nil {
		faultAt.Store(&stop)
	}
	return err
}

// faultFrom: the fault point that v (<step>:<nth>:<kill|fail>) says: the
// nth time a write comes to step (write, durable, sync, commit, tell), kill sends
// the process SIGKILL and fail fails the write there. Each is said on
// stderr first, so the matrix sees that it took effect.
func faultFrom(v string) (func(step, path string) error, error) {
	parts := strings.Split(v, ":")
	var nth int64
	if len(parts) == 3 {
		nth, _ = strconv.ParseInt(parts[1], 10, 64)
	}
	if len(parts) != 3 || nth < 1 || (parts[2] != "kill" && parts[2] != "fail") {
		return nil, fmt.Errorf("ZONE_FAULT=%q: not <step>:<nth>:<kill|fail>", v)
	}
	at, how := parts[0], parts[2]
	var seen atomic.Int64
	return func(step, path string) error {
		if step != at || seen.Add(1) != nth {
			return nil
		}
		fmt.Fprintf(os.Stderr, "fault point %s %d (%q): %s\n", step, nth, path, how)
		if how == "fail" {
			return errors.New("fault point " + step + ": fail")
		}
		if p, err := os.FindProcess(os.Getpid()); err == nil {
			_ = p.Kill()
		}
		select {} // the kill lands; nothing after it runs
	}, nil
}

// fault: what the fault point says of a write at step for path.
func fault(step, path string) error {
	if f := faultAt.Load(); f != nil {
		return (*f)(step, path)
	}
	return nil
}
