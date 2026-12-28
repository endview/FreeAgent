package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/endview/freeagent/internal/harness"
)

const oneShotLease = 15 * time.Minute

func runWeb(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	return runWebWithBrowser(ctx, args, stdin, stdout, stderr, openBrowser)
}

func runWebWithBrowser(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, browser func(string) error) error {
	var exitOnStdinClose bool
	filtered := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == "--exit-on-stdin-close" {
			exitOnStdinClose = true
			continue
		}
		filtered = append(filtered, arg)
	}
	flags := flag.NewFlagSet("web", flag.ContinueOnError)
	flags.SetOutput(stderr)
	data := flags.String("data-dir", defaultDataDir(), "current Harness data directory")
	port := flags.Int("port", 0, "loopback port; 0 chooses an available port")
	open := flags.Bool("open-browser", false, "open the local Chat in the default Windows browser")
	serviceMode := flags.Bool("service", false, "Linux non-root service; suppress private launch URL")
	webUI := flags.String("webui", "", "server installation browser access: on or off")
	privateDaemon := flags.Bool("private-daemon", false, "suppress local launch capability in instance logs")
	if err := parseFlags(flags, filtered); err != nil {
		return err
	}
	if flags.NArg() != 0 || *port < 0 || *port > 65535 {
		return usageErr("web: invalid port or arguments")
	}
	if err := resolveDataDir(data); err != nil {
		return err
	}
	if *webUI != "" && (!*serviceMode || (*webUI != "on" && *webUI != "off")) {
		return usageErr("web: --webui=on|off requires --service")
	}
	if *serviceMode {
		if err := validateServiceMode(); err != nil {
			return err
		}
		if *open || exitOnStdinClose {
			return usageErr("service mode cannot open a browser or depend on stdin")
		}
	}
	stdinClosed := make(chan struct{})
	if exitOnStdinClose {
		go func() { _, _ = io.Copy(io.Discard, stdin); close(stdinClosed) }()
	}
	tasks, closeAll, err := harness.OpenTasks(ctx, *data, harness.Adapters{})
	if err != nil {
		return err
	}
	defer closeAll()
	portSet := false
	flags.Visit(func(item *flag.Flag) {
		if item.Name == "port" {
			portSet = true
		}
	})
	if !portSet {
		*port = tasks.Config().Server.Port
	}
	mode := "interactive"
	if *serviceMode {
		mode = "service"
	}
	owner, err := startLocalOwnerMode(ctx, tasks, *data, *port, false, mode, *webUI)
	if err != nil {
		return err
	}
	defer owner.Close()
	if exitOnStdinClose {
		go func() {
			select {
			case <-stdinClosed:
				owner.handler.ArmIdleShutdown()
			case <-ctx.Done():
			}
		}()
	}
	address := owner.address
	if *serviceMode || *privateDaemon {
		_, _ = fmt.Fprintf(stdout, "FreeAgent service ready; generation=%s; use owner status/url locally\n", owner.publish.Info.Generation)
	} else {
		_, _ = fmt.Fprintln(stdout, address)
		_, _ = fmt.Fprintln(stderr, "Local single-Agent Chat. Keep this launch address private. Closing the browser does not stop tasks.")
	}
	if *open {
		if err := browser(address); err != nil {
			_, _ = fmt.Fprintln(stderr, "The browser could not open. Open the launch address above manually.")
		}
	}
	select {
	case <-owner.done:
		return owner.Close()
	case <-ctx.Done():
		return owner.Close()
	case <-owner.handler.StopRequested():
		return errors.Join(tasks.OwnerError(), owner.Close())
	}
}
