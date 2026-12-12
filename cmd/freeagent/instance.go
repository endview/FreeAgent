package main

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/instancehost"
	"github.com/endview/freeagent/internal/postgres"
)

func registerExistingDefault() error { return instancehost.RegisterDefault() }

func hostRuntime() instancehost.Runtime {
	exe, _ := os.Executable()
	return instancehost.Runtime{Executable: exe}
}
func runInstance(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return usageErr("instance <create|list|start|stop|url|host>")
	}
	if err := registerExistingDefault(); err != nil {
		return err
	}
	if args[0] == "host" {
		return runInstanceHost(ctx, args[1:], stdout, stderr)
	}
	rt := hostRuntime()
	if args[0] == "list" {
		rows, err := rt.List(ctx)
		if err != nil {
			return err
		}
		// Keep the CLI's local routing information available to existing callers.
		type view struct {
			apppaths.Instance
			Running bool   `json:"running"`
			Origin  string `json:"origin,omitempty"`
		}
		result := []view{}
		for _, v := range rows {
			item, e := apppaths.FindInstance(v.Name)
			if e != nil {
				return e
			}
			row := view{Instance: item, Running: v.State == "running"}
			if row.Running {
				if client, e := instancehost.Client(ctx, item); e == nil {
					row.Origin = client.Origin
				}
			}
			result = append(result, row)
		}
		return writeJSON(stdout, map[string]any{"instances": result, "notice": "同一系统账号下的实例之间，命令执行不隔离"})
	}
	if len(args) < 2 {
		return usageErr("instance: name required")
	}
	name := args[1]
	switch args[0] {
	case "create":
		flags := flag.NewFlagSet("instance create", flag.ContinueOnError)
		flags.SetOutput(stderr)
		workspace := flags.String("workspace", "", "absolute workspace")
		if err := flags.Parse(args[2:]); err != nil {
			return err
		}
		if flags.NArg() != 0 || *workspace == "" {
			return usageErr("instance create NAME --workspace DIR")
		}
		work, err := filepath.Abs(*workspace)
		if err != nil {
			return err
		}
		if err = rt.Create(ctx, name, work); err != nil {
			return err
		}
		item, err := apppaths.FindInstance(name)
		if err != nil {
			return err
		}
		return writeJSON(stdout, item)
	case "start":
		if len(args) != 2 {
			return usageErr("instance start NAME")
		}
		if err := rt.Start(ctx, name); err != nil {
			return err
		}
		item, err := apppaths.FindInstance(name)
		if err != nil {
			return err
		}
		client, err := instancehost.Client(ctx, item)
		if err != nil {
			return err
		}
		return writeJSON(stdout, map[string]any{"name": name, "core_id": item.CoreID, "origin": client.Origin, "running": true})
	case "stop":
		if len(args) != 2 {
			return usageErr("instance stop NAME")
		}
		if err := rt.Stop(ctx, name); err != nil {
			return err
		}
		return writeJSON(stdout, map[string]bool{"stopped": true})
	case "url":
		if len(args) != 2 {
			return usageErr("instance url NAME")
		}
		url, err := rt.Entry(ctx, name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(stdout, url+"\n")
		return err
	default:
		return usageErr("unsupported instance action")
	}
}

func runInstanceHost(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) < 1 {
		return usageErr("instance host <status|configure|approve|reject> [--workspace-root DIR] [--public] [--visible-json NAMES] [--revision N] [--id ID --hash HASH]")
	}
	flags := flag.NewFlagSet("instance host", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("workspace-root", "", "workspace parent")
	pub := flags.Bool("public", false, "allow authenticated public requests")
	names := flags.String("visible-json", "[]", "visible instance names JSON")
	revision := flags.Uint64("revision", 0, "expected host settings or request revision")
	id := flags.String("id", "", "request ID")
	hash := flags.String("hash", "", "preview digest")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return usageErr("unexpected host arguments")
	}
	item, err := apppaths.FindInstance("default")
	if err != nil {
		return err
	}
	m := instancehost.Manager{CoreID: item.CoreID, Backend: hostRuntime(), Authority: func() (string, string, error) { return hostAdministrator(item.DataDir) }}
	switch args[0] {
	case "status":
		s, err := m.Snapshot(ctx, instancehost.Actor{})
		if err != nil {
			return err
		}
		return writeJSON(stdout, s)
	case "inspect":
		result, err := m.Inspect(*id, instancehost.Actor{})
		if err != nil {
			return err
		}
		return writeJSON(stdout, result)
	case "configure":
		var visible []string
		if err = json.Unmarshal([]byte(*names), &visible); err != nil {
			return err
		}
		if err = m.Configure(ctx, instancehost.Settings{WorkspaceRoot: *root, PublicEnabled: *pub, PublicNames: visible}, *revision); err != nil {
			return err
		}
		s, err := m.Snapshot(ctx, instancehost.Actor{})
		if err != nil {
			return err
		}
		return writeJSON(stdout, s)
	case "approve", "reject":
		result, err := m.Decide(ctx, instancehost.Command{Action: args[0], ID: *id, Hash: *hash, Revision: *revision}, instancehost.Actor{})
		if err != nil {
			return err
		}
		return writeJSON(stdout, result)
	default:
		return usageErr("unsupported host management action")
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
	// Doctor must be able to report a missing or damaged postgres.json.
	// Use the indexed key path, but do not register an instance just to
	// diagnose it. A requested reconciliation still goes through OpenTasks.
	if len(args) > 0 && args[0] == "doctor" {
		item.KeysFile, err = apppaths.KeysFileFor(data)
		if err != nil {
			return nil, err
		}
		ok = true
	} else if _, e := os.Stat(filepath.Join(data, "config.json")); e == nil {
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
