package main

import (
	"context"
	"encoding/json"
	"flag"
	"github.com/endview/freeagent/internal/coord"
	"github.com/endview/freeagent/internal/harness"
	"io"
	"strings"
)

func runCoordinate(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return usageErr("coordinate <settings|configure|document.publish|document.list|document.read|document.revoke|job.create|job.list|room.save|room.list|room.pause|post.append|post.list|write.request|write.list|write.approve> [flags]")
	}
	flags := flag.NewFlagSet("coordinate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	data := flags.String("data-dir", defaultDataDir(), "Core data directory")
	id := flags.String("id", "", "stable object/request ID")
	revision := flags.Int64("revision", 0, "expected revision")
	target := flags.String("target", "", "Core ID, room ID, or dedicated space for configure")
	title := flags.String("title", "", "title")
	text := flags.String("text", "", "published text")
	members := flags.String("members", "", "comma-separated Core IDs")
	targets := flags.String("targets", "", "comma-separated mentioned Core IDs")
	hash := flags.String("hash", "", "exact B preview hash")
	enabled := flags.Bool("enabled", false, "enable coordination or pause a room")
	rooms := flags.Bool("rooms", false, "enable room replies")
	writes := flags.Bool("writes", false, "enable explicitly confirmed remote files")
	input := flags.Bool("json-stdin", false, "read remaining command fields as JSON from stdin")
	if err := parseFlags(flags, args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return usageErr("coordinate: unexpected arguments")
	}
	if err := resolveDataDir(data); err != nil {
		return err
	}
	c := coord.Command{Action: args[0], ID: *id, Revision: *revision, Target: *target, Title: *title, Text: *text, Hash: *hash, Enabled: *enabled}
	split := func(s string) []string {
		if strings.TrimSpace(s) == "" {
			return nil
		}
		var out []string
		for _, v := range strings.Split(s, ",") {
			out = append(out, strings.TrimSpace(v))
		}
		return out
	}
	c.Members, c.Targets = split(*members), split(*targets)
	if *input {
		raw, err := io.ReadAll(io.LimitReader(stdin, (512<<10)+1))
		if err != nil {
			return err
		}
		if len(raw) > 512<<10 || json.Unmarshal(raw, &c) != nil {
			return usageErr("coordinate: invalid bounded JSON command")
		}
		c.Action = args[0]
	}
	if c.Action == "configure" && (!*input || len(c.Arguments) == 0) {
		c.Arguments, _ = json.Marshal(map[string]bool{"rooms": *rooms, "writes": *writes})
	}
	if client, err := interactiveOwner(ctx, *data); err == nil {
		var result json.RawMessage
		if err = client.Coordinate(ctx, c, &result); err != nil {
			return err
		}
		return writeJSON(stdout, result)
	}
	tasks, closeAll, err := harness.OpenTasks(ctx, *data, harness.Adapters{})
	if err != nil {
		return err
	}
	defer closeAll()
	result, err := tasks.CoordinationCommand(ctx, c)
	if err != nil {
		return err
	}
	return writeJSON(stdout, result)
}
