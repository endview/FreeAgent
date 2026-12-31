package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/endview/freeagent/internal/winlaunch"
)

type channelOwner interface {
	ChannelWorkers() map[string]string
	ChannelWorkerState(id, revision, state string)
}

type channelProcess struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func startChannelProcess(parent context.Context, data string, service bool, owner channelOwner) *channelProcess {
	ctx, cancel := context.WithCancel(parent)
	manager := &channelProcess{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(manager.done)
		executable, err := os.Executable()
		if err != nil {
			return
		}
		name := "freeagent-channel"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		program := filepath.Join(filepath.Dir(executable), name)
		dir := filepath.Join(data, "channel-runtime")
		cursors := filepath.Join(dir, "cursors")
		// Installed services retain the cursor directory used by the original unit.
		if home, err := os.UserHomeDir(); service && err == nil && filepath.Clean(data) == filepath.Join(home, "data", "Harness-pg-v1") {
			cursors = filepath.Join(home, "channel-progress")
		}
		superviseChannels(ctx, owner.ChannelWorkers, time.Second, func(ctx context.Context, id, rev string) {
			runChannelWorker(ctx, program, filepath.Join(dir, id+".json"), cursors, func(state string) { owner.ChannelWorkerState(id, rev, state) })
		})
	}()
	return manager
}

func (m *channelProcess) Close() {
	if m != nil {
		m.cancel()
		<-m.done
	}
}

// Reconcile only live bridge entries. Never launch a stale file after a crash.
// Wait for the old account to release its platform lock before replacing it.
func superviseChannels(ctx context.Context, snapshot func() map[string]string, interval time.Duration, run func(context.Context, string, string)) {
	type worker struct {
		revision string
		cancel   context.CancelFunc
		done     chan struct{}
	}
	active := map[string]worker{}
	defer func() {
		for _, w := range active {
			w.cancel()
		}
		for _, w := range active {
			<-w.done
		}
	}()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		desired := snapshot()
		for id, w := range active {
			if w.revision != desired[id] {
				w.cancel()
			}
			select {
			case <-w.done:
				delete(active, id)
			default:
			}
		}
		for id, rev := range desired {
			if _, exists := active[id]; exists {
				continue
			}
			child, cancel := context.WithCancel(ctx)
			w := worker{rev, cancel, make(chan struct{})}
			active[id] = w
			go func() { defer close(w.done); defer cancel(); run(child, id, rev) }()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runChannelWorker(ctx context.Context, program, path, cursors string, report func(string)) {
	delay := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		report("starting")
		child, err := winlaunch.Start(ctx, winlaunch.Spec{Command: program, Args: []string{"--state-dir", cursors, "--bootstrap-file", path}, Env: channelEnvironment(), Mode: winlaunch.ModeHost})
		if err == nil {
			report("running")
			var wg sync.WaitGroup
			for _, r := range []io.Reader{child.Stdout(), child.Stderr()} {
				wg.Add(1)
				go func() { defer wg.Done(); _, _ = io.Copy(io.Discard, r) }()
			}
			exited := make(chan struct{})
			go func() { _, _ = child.Wait(context.Background()); close(exited) }()
			select {
			case <-ctx.Done():
				child.Terminate()
				select {
				case <-exited:
				case <-time.After(5 * time.Second):
					_ = child.Kill()
					<-exited
				}
			case <-exited:
			}
			wg.Wait()
			_ = child.Close()
		}
		if ctx.Err() != nil {
			return
		}
		report("backoff")
		if time.Since(started) > time.Minute {
			delay = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(delay*2, 30*time.Second)
	}
}

func channelEnvironment() []string {
	var env []string
	// The transport receives its own credential through the private bootstrap,
	// not the model's credential variables inherited by the Owner.
	for _, name := range []string{"PATH", "SystemRoot", "WINDIR", "COMSPEC", "TEMP", "TMP", "TMPDIR", "HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "LANG", "LC_ALL", "TZ", "XDG_CACHE_HOME", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}
