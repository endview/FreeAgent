package main

import (
	"context"
	"encoding/json"
	"flag"
	"io"

	"github.com/endview/freeagent/internal/harness"
)

// Reuse the Owner's interactive transport, including preview hashes and revisions.
func runMembers(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return usageErr("members <list|open|request> [--data-dir path] [--id member-id]")
	}
	f := flag.NewFlagSet("members "+args[0], flag.ContinueOnError)
	f.SetOutput(stderr)
	data := f.String("data-dir", defaultDataDir(), "Core data directory")
	id := f.String("id", "", "member ID")
	if err := parseFlags(f, args[1:]); err != nil {
		return err
	}
	c := harness.MemberCommand{Action: args[0], Member: harness.MemberProfile{ID: *id}}
	switch args[0] {
	case "list":
	case "open":
		if *id == "" {
			return usageErr("members open requires --id")
		}
	case "request":
		raw, err := io.ReadAll(io.LimitReader(stdin, 65537))
		if err != nil || len(raw) > 65536 || json.Unmarshal(raw, &c) != nil || c.Action == "" {
			return usageErr("members request requires one JSON command on stdin")
		}
	default:
		return usageErr("members <list|open|request>")
	}
	client, err := interactiveOwner(ctx, *data)
	if err != nil {
		return err
	}
	var result json.RawMessage
	if err = client.Members(ctx, c, &result); err != nil {
		return err
	}
	return writeJSON(stdout, result)
}
