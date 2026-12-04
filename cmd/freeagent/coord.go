package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/mailbox"
	"github.com/endview/freeagent/internal/postgres"
)

func coordDirectory(name string) (string, error) {
	return apppaths.InstanceDirectory("mailbox-" + name)
}
func runCoord(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) < 2 {
		return usageErr("coord <init|start|stop|pair|revoke> NAME [--instance NAME]")
	}
	action, name := args[0], args[1]
	data, err := coordDirectory(name)
	if err != nil {
		return err
	}
	flags := flag.NewFlagSet("coord "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	instance := flags.String("instance", "", "member instance name")
	source := flags.String("model-source", "local", "local, official or relay; informational only")
	listen := flags.String("listen", "127.0.0.1:0", "loopback backend listener behind HTTPS proxy")
	coreID := flags.String("core-id", "", "remote member Core ID")
	tokenOut := flags.String("token-out", "", "new private credential file; never print token")
	if err = flags.Parse(args[2:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return usageErr("coord: unexpected arguments")
	}
	switch action {
	case "init":
		if os.Getenv(postgres.ServiceFileEnv) != "" {
			return errors.New("coord: unset FREEAGENT_PG_SERVICE_FILE; mailbox requires independent managed PostgreSQL")
		}
		id, e := mailbox.Init(ctx, data)
		if e != nil {
			return e
		}
		store, e := mailbox.Open(ctx, data)
		if e != nil {
			return e
		}
		defer store.Close()
		if e = coord.Install(ctx, data); e != nil {
			return e
		}
		return writeJSON(stdout, map[string]string{"coord_id": id, "data_dir": data})
	case "upgrade":
		store, e := mailbox.Open(ctx, data)
		if e != nil {
			return e
		}
		defer store.Close()
		return coord.Install(ctx, data)
	case "configure":
		host, _, e := net.SplitHostPort(*listen)
		if e != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
			return errors.New("coord: backend must listen on a numeric loopback address; terminate HTTPS at the proxy")
		}
		return writeCoordConfig(data, *listen)
	case "issue":
		if *coreID == "" || *tokenOut == "" || strings.ContainsAny(*coreID, "/\x00\r\n") {
			return usageErr("coord issue NAME --core-id ID --token-out NEW_PRIVATE_FILE")
		}
		token := postgres.ID() + postgres.ID()
		f, e := os.OpenFile(*tokenOut, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, e = f.WriteString(token)
		e = errors.Join(e, f.Sync(), f.Close())
		if e != nil {
			return e
		}
		if e = mailbox.RegisterMember(ctx, data, *coreID, token, *source, false); e != nil {
			return e
		}
		return writeJSON(stdout, map[string]string{"core_id": *coreID, "credential_file": *tokenOut})
	case "pair", "revoke", "unpair":
		if action == "revoke" && *coreID != "" {
			return mailbox.RevokeMember(ctx, data, *coreID)
		}
		if err = registerExistingDefault(); err != nil {
			return err
		}
		item, e := apppaths.FindInstance(*instance)
		if e != nil {
			return e
		}
		if action == "pair" {
			err = harness.PairMailbox(ctx, item.DataDir, data, *source)
		} else if action == "unpair" {
			err = harness.UnpairMailbox(ctx, item.DataDir, data, *source)
		} else {
			err = harness.RevokeMailbox(ctx, item.DataDir, data, *source)
		}
		if err != nil {
			return err
		}
		return writeJSON(stdout, map[string]any{"core_id": item.CoreID, "action": action, "restart_owner": action == "pair"})
	case "stop":
		raw, e := os.ReadFile(filepath.Join(data, "mailbox-discovery.json"))
		if e != nil {
			return e
		}
		var info mailbox.Discovery
		if json.Unmarshal(raw, &info) != nil {
			return errors.New("coord: invalid discovery")
		}
		if err = os.WriteFile(filepath.Join(data, "mailbox-stop"), []byte(info.Generation), 0600); err != nil {
			return err
		}
		return writeJSON(stdout, map[string]bool{"stop_requested": true})
	case "start":
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		log, e := os.OpenFile(filepath.Join(data, "mailbox.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		defer log.Close()
		child := exec.Command(exe, "coord", "serve", name)
		child.Stdout, child.Stderr = log, log
		detachInstance(child)
		if e = child.Start(); e != nil {
			return e
		}
		go child.Wait()
		return writeJSON(stdout, map[string]any{"pid": child.Process.Pid, "data_dir": data, "starting": true})
	case "serve":
		return serveCoord(ctx, data, stdout)
	default:
		return usageErr("coord: unsupported action")
	}
}
func serveCoord(ctx context.Context, data string, stdout io.Writer) error {
	store, err := mailbox.Open(ctx, data)
	if err != nil {
		return err
	}
	defer store.Close()
	listen := "127.0.0.1:0"
	if raw, e := os.ReadFile(filepath.Join(data, "coord-listener.json")); e == nil {
		var v struct{ Listen string }
		if json.Unmarshal(raw, &v) != nil {
			return errors.New("coord: invalid listener configuration")
		}
		listen = v.Listen
	} else if !errors.Is(e, os.ErrNotExist) {
		return e
	}
	host, _, err := net.SplitHostPort(listen)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("coord: invalid loopback listener")
	}
	listener, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	defer listener.Close()
	info := mailbox.Discovery{CoordID: store.CoordID, Origin: "http://" + listener.Addr().String(), Generation: postgres.ID()}
	raw, _ := json.Marshal(info)
	if err = os.WriteFile(filepath.Join(data, "mailbox-discovery.json"), raw, 0600); err != nil {
		return err
	}
	defer os.Remove(filepath.Join(data, "mailbox-discovery.json"))
	coordination := &coord.Server{Mailbox: store}
	mux := http.NewServeMux()
	mux.Handle("/coordination", coordination)
	mux.Handle("/", store)
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 3 * time.Second, IdleTimeout: 30 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	_, _ = fmt.Fprintf(stdout, "mailbox ready: %s %s\n", info.CoordID, info.Origin)
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	maintenance := time.NewTicker(time.Minute)
	scheduling := time.NewTicker(time.Second)
	defer scheduling.Stop()
	defer maintenance.Stop()
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-scheduling.C:
			_ = coordination.Tick(ctx)
		case <-maintenance.C:
			if err := store.Maintain(ctx); err != nil {
				_, _ = fmt.Fprintln(stdout, "mailbox: retention maintenance failed")
			}
		case err := <-done:
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		case <-ticker.C:
			if stop, e := os.ReadFile(filepath.Join(data, "mailbox-stop")); e == nil && string(stop) == info.Generation {
				_ = os.Remove(filepath.Join(data, "mailbox-stop"))
				return nil
			}
		}
	}
}

func writeCoordConfig(data, listen string) error {
	raw, _ := json.Marshal(map[string]string{"Listen": listen})
	f, err := os.CreateTemp(data, ".coord-listener-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(data, "coord-listener.json"))
}
