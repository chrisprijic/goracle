package bugsearch

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DefaultSetupTimeoutSec bounds one setup or treeSetup command.
const DefaultSetupTimeoutSec = 900

// setupTimeoutSec is the manifest's setupTimeoutSec, else
// BUG_SEARCH_SETUP_TIMEOUT_SEC, else 900 seconds.
func setupTimeoutSec(repo *Repo, env Env) (float64, error) {
	if repo.SetupTimeoutSec > 0 {
		return repo.SetupTimeoutSec, nil
	}
	v := env("BUG_SEARCH_SETUP_TIMEOUT_SEC")
	if v == "" {
		return DefaultSetupTimeoutSec, nil
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || n <= 0 || math.IsInf(n, 0) || math.IsNaN(n) {
		return 0, fmt.Errorf("BUG_SEARCH_SETUP_TIMEOUT_SEC must be a positive number, got %s", v)
	}
	return n, nil
}

var (
	quoted      = regexp.MustCompile(`'[^']*'|"(?:[^"\\]|\\.)*"`)
	shellSyntax = regexp.MustCompile("[;&|()<>`\n]|\\$\\(")
)

// isPnpmInstall: one pnpm install (pnpm's command is its first word after
// its own options) and no shell operator outside quotes.
func isPnpmInstall(command string) bool {
	bare := quoted.ReplaceAllString(command, "''")
	words := strings.Fields(bare)
	if len(words) == 0 || words[0] != "pnpm" || shellSyntax.MatchString(bare) {
		return false
	}
	i := 1
	for i < len(words) && strings.HasPrefix(words[i], "-") {
		switch words[i] {
		case "-C", "--dir", "-F", "--filter":
			i += 2
		default:
			i++
		}
	}
	return i < len(words) && (words[i] == "install" || words[i] == "i")
}

// markerWritten: pnpm's marker is new or retimed, at or after the start's second.
func markerWritten(before, after *time.Time, start time.Time) bool {
	return after != nil && (before == nil || !after.Equal(*before)) && !after.Before(start.Truncate(time.Second))
}

// SetupResult is a setup command's end. PnpmHang marks a lone pnpm install
// that timed out after writing node_modules/.modules.yaml: a success.
type SetupResult struct {
	PnpmHang bool
	Code     int
	// Output is the last 4000 characters of stdout and stderr.
	Output   string
	TimedOut bool
}

func (r SetupResult) failed() bool { return !r.PnpmHang && (r.Code != 0 || r.TimedOut) }

func mtime(path string) *time.Time {
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	t := st.ModTime()
	return &t
}

func runSetupCommand(ctx context.Context, command, dir string, timeoutSec float64, env []string) (SetupResult, error) {
	marker := filepath.Join(dir, "node_modules", ".modules.yaml")
	before, start := mtime(marker), time.Now()
	r, err := runCapture(ctx, "sh", []string{"-c", command}, RunOptions{Dir: dir, Env: env, Timeout: seconds(timeoutSec)})
	if err != nil {
		return SetupResult{}, err
	}
	return setupResult(command, r, markerWritten(before, mtime(marker), start)), nil
}

// setupResult is how a setup command ended. A lone pnpm install that ran
// past its limit after it wrote its marker counts as done.
func setupResult(command string, r RunResult, wroteMarker bool) SetupResult {
	if r.TimedOut && wroteMarker && isPnpmInstall(command) {
		return SetupResult{PnpmHang: true}
	}
	out := []rune(r.Stdout + r.Stderr)
	return SetupResult{Code: r.Code, Output: string(out[max(0, len(out)-4000):]), TimedOut: r.TimedOut}
}

func seconds(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

func pnpmHangWarning(where, command string, timeoutSec float64) string {
	return fmt.Sprintf("%s: warning: pnpm did not exit within %gs but node_modules/.modules.yaml was written after it started; counting the install as done (process group killed): %s", where, timeoutSec, command)
}

func setupFailure(where, command string, r SetupResult, timeoutSec float64, at string) string {
	if r.TimedOut {
		return fmt.Sprintf("%s timed out%s after %gs (process group killed; raise the manifest's setupTimeoutSec or BUG_SEARCH_SETUP_TIMEOUT_SEC): %s\n%s", where, at, timeoutSec, command, r.Output)
	}
	return fmt.Sprintf("%s failed%s (exit %d, limit %gs): %s\n%s", where, at, r.Code, timeoutSec, command, r.Output)
}

// runSetup runs commands in order in dir, stopping at the first failure.
func runSetup(ctx context.Context, commands []string, dir, where, at string, timeoutSec float64, env []string, log func(string)) error {
	for _, cmd := range commands {
		r, err := runSetupCommand(ctx, cmd, dir, timeoutSec, env)
		if err != nil {
			return err
		}
		if r.PnpmHang {
			log(pnpmHangWarning(where+at, cmd, timeoutSec))
		} else if r.failed() {
			return fmt.Errorf("%s", setupFailure(where, cmd, r, timeoutSec, at))
		}
	}
	return nil
}
