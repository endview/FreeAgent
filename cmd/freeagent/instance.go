package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/handoff"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/postgres"
)

func registerExistingDefault() error {
	data, err := apppaths.DataDir()
	if err != nil {
		return err
	}
	if _, err = os.Stat(filepath.Join(data, postgres.ConfigFile)); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	c, err := postgres.Read(filepath.Join(data, postgres.ConfigFile))
	if err != nil {
		return err
	}
	keys, err := apppaths.KeysFileFor(data)
	if err != nil {
		return err
	}
	_, err = apppaths.RegisterInstance(apppaths.Instance{CoreID: c.CoreID, DataDir: data, KeysFile: keys})
	return err
}

func runInstance(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return usageErr("instance <create|list|start|stop|url> [name] [--workspace DIR]")
	}
	action := args[0]
	if action == "list" {
		if err := registerExistingDefault(); err != nil {
			return err
		}
		items, err := apppaths.Instances()
		if err != nil {
			return err
		}
		type view struct {
			apppaths.Instance
			Running bool   `json:"running"`
			Origin  string `json:"origin,omitempty"`
		}
		rows := make([]view, 0, len(items))
		for _, item := range items {
			v := view{Instance: item}
			if info, _, _, e := handoff.Read(item.DataDir); e == nil {
				probe, cancel := context.WithTimeout(ctx, time.Second)
				client, e := interactiveOwner(probe, item.DataDir)
				if e == nil {
					_, e = client.State(probe)
				}
				cancel()
				if e == nil {
					v.Running = true
					v.Origin = info.Origin
				}
			}
			rows = append(rows, v)
		}
		return writeJSON(stdout, map[string]any{"instances": rows, "notice": "同一系统账号下的实例之间，命令执行不隔离"})
	}
	if len(args) < 2 {
		return usageErr("instance: name required")
	}
	name := args[1]
	if action == "create" {
		flags := flag.NewFlagSet("instance create", flag.ContinueOnError)
		flags.SetOutput(stderr)
		workspace := flags.String("workspace", "", "workspace outside private application state")
		if err := flags.Parse(args[2:]); err != nil {
			return err
		}
		if flags.NArg() != 0 || *workspace == "" {
			return usageErr("instance create NAME --workspace DIR")
		}
		if os.Getenv(postgres.ServiceFileEnv) != "" {
			return errors.New("instance: unset FREEAGENT_PG_SERVICE_FILE; named instances require their own managed PostgreSQL")
		}
		if err := registerExistingDefault(); err != nil {
			return err
		}
		base, err := apppaths.InstanceDirectory(name)
		if err != nil {
			return err
		}
		if _, err = os.Lstat(base); !errors.Is(err, os.ErrNotExist) {
			return errors.New("instance: directory already exists or is unavailable")
		}
		work, err := filepath.Abs(*workspace)
		if err != nil {
			return err
		}
		if err = os.MkdirAll(work, 0700); err != nil {
			return err
		}
		data := filepath.Join(base, apppaths.DataFormat)
		files, err := harness.NewFileTools(work, data)
		if err != nil {
			return err
		}
		files.Close()
		if err = harness.InitStore(ctx, data); err != nil {
			return err
		}
		if err = harness.WriteConfig(data, harness.DefaultConfig(work)); err != nil {
			return err
		}
		c, err := postgres.Read(filepath.Join(data, postgres.ConfigFile))
		if err != nil {
			return err
		}
		item, err := apppaths.RegisterInstance(apppaths.Instance{Name: name, CoreID: c.CoreID, DataDir: data, KeysFile: filepath.Join(base, "keys.json"), Named: true})
		if err != nil {
			return err
		}
		return writeJSON(stdout, item)
	}
	item, err := apppaths.FindInstance(name)
	if err != nil {
		return err
	}
	if action == "stop" || action == "url" {
		return runOwner(ctx, []string{action, "--data-dir", item.DataDir}, stdout, stderr)
	}
	if action != "start" || len(args) != 2 {
		return usageErr("instance <start|stop|url> NAME")
	}
	if os.Getenv(postgres.ServiceFileEnv) != "" {
		return errors.New("instance: unset FREEAGENT_PG_SERVICE_FILE before starting a named instance")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	logs := filepath.Join(filepath.Dir(item.DataDir), "logs")
	if err = os.MkdirAll(logs, 0700); err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(logs, "owner.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	child := exec.Command(exe, "web", "--data-dir", item.DataDir, "--port", "0", "--private-daemon")
	child.Stdout, child.Stderr = log, log
	detachInstance(child)
	if err = child.Start(); err != nil {
		return err
	}
	go child.Wait()
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("instance: startup not confirmed; inspect %s", filepath.Join(logs, "owner.log"))
		case <-tick.C:
			probe, cancel := context.WithTimeout(ctx, time.Second)
			client, e := interactiveOwner(probe, item.DataDir)
			if e == nil {
				_, e = client.State(probe)
			}
			cancel()
			if e == nil {
				return writeJSON(stdout, map[string]any{"name": name, "core_id": item.CoreID, "origin": client.Origin, "running": true})
			}
		}
	}
}

// scopeInstance also covers legacy --data-dir clients, including key commands.
func scopeInstance(args []string) (func(), error) {
	if len(args) > 0 && (args[0] == "help" || args[0] == "--help" || args[0] == "--version" || args[0] == "-h") {
		return func() {}, nil
	}
	data := ""
	for i, arg := range args {
		if (arg == "--data-dir" || arg == "-data-dir") && i+1 < len(args) {
			data = args[i+1]
		}
		if strings.HasPrefix(arg, "--data-dir=") || strings.HasPrefix(arg, "-data-dir=") {
			_, data, _ = strings.Cut(arg, "=")
		}
	}
	if data == "" {
		var err error
		data, err = apppaths.DataDir()
		if err != nil {
			return func() {}, nil
		}
	}
	item, ok, err := apppaths.InstanceForData(data)
	if err != nil {
		return nil, err
	}
	if _, e := os.Stat(filepath.Join(data, "config.json")); e == nil {
		c, e := postgres.Read(filepath.Join(data, postgres.ConfigFile))
		if e != nil {
			return nil, e
		}
		keys, e := apppaths.KeysFileFor(data)
		if e != nil {
			return nil, e
		}
		item, e = apppaths.RegisterInstance(apppaths.Instance{CoreID: c.CoreID, DataDir: data, KeysFile: keys})
		if e != nil {
			return nil, e
		}
		ok = true
	}
	if !ok {
		return func() {}, nil
	}
	old, set := os.LookupEnv(apppaths.KeysFileEnv)
	if err = os.Setenv(apppaths.KeysFileEnv, item.KeysFile); err != nil {
		return nil, err
	}
	return func() {
		if set {
			_ = os.Setenv(apppaths.KeysFileEnv, old)
		} else {
			_ = os.Unsetenv(apppaths.KeysFileEnv)
		}
	}, nil
}
