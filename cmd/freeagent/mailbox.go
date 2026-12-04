package main

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"strings"

	"github.com/endview/freeagent/internal/harness"
)

func runMailbox(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) < 1 {
		return usageErr("mailbox <status|configure|sync|preview|send|resend|mute|cancel|summarize> [flags]")
	}
	action := args[0]
	flags := flag.NewFlagSet("mailbox "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	data := flags.String("data-dir", defaultDataDir(), "Core data directory")
	space := flags.String("space", "", "dedicated local space")
	directory := flags.String("directory", "", "one directory inside workspace")
	sample := flags.String("sample", "", "ordinary UTF-8 report sample, relative to workspace")
	enabled := flags.Bool("enabled", false, "accept remote tasks")
	chat := flags.String("session", "", "source local conversation")
	target := flags.String("target", "", "target core_id")
	instructions := flags.String("instructions", "", "task to preview")
	version := flags.String("material-version", "1", "material snapshot version")
	request := flags.String("request", "", "delegation request key")
	confirm := flags.String("confirm", "", "exact preview hash")
	materialStdin := flags.Bool("materials-stdin", false, "read reviewed materials from stdin, at most 24 KiB")
	origin := flags.String("url", "", "remote HTTPS coordination origin")
	coordID := flags.String("coord-id", "", "expected coordination identity")
	tokenStdin := flags.Bool("token-stdin", false, "read member credential from stdin")
	if err := parseFlags(flags, args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return usageErr("mailbox: unexpected arguments")
	}
	if err := resolveDataDir(data); err != nil {
		return err
	}
	if action == "disconnect" {
		return harness.DisconnectRemoteMailbox(ctx, *data)
	}
	if action == "connect" {
		var token []byte
		var err error
		if *tokenStdin {
			token, err = io.ReadAll(io.LimitReader(stdin, 4097))
		} else {
			token, err = promptSecret(ctx, stdin, stderr, "Member token (hidden): ")
		}
		if err != nil {
			return err
		}
		defer func() {
			for i := range token {
				token[i] = 0
			}
		}()
		if len(token) > 4096 {
			return usageErr("mailbox: token too large")
		}
		if err = harness.PairRemoteMailbox(ctx, *data, *origin, *coordID, strings.TrimSpace(string(token))); err != nil {
			return err
		}
		return writeJSON(stdout, map[string]bool{"paired": true, "restart_owner": true})
	}
	// Uses the existing authenticated local attach surface when Owner is live.
	if client, err := interactiveOwner(ctx, *data); err == nil {
		input := map[string]any{"action": action, "space_id": *space, "directory": *directory, "sample": *sample, "enabled": *enabled, "conversation_id": *chat, "target": *target, "instructions": *instructions, "version": *version, "request_key": *request, "hash": *confirm}
		if action == "configure" {
			var status struct {
				Settings harness.MailboxSettings `json:"settings"`
			}
			if err = client.Mailbox(ctx, map[string]string{"action": "status"}, &status); err != nil {
				return err
			}
			input["expected_revision"] = status.Settings.Revision
		}
		if *materialStdin {
			raw, e := io.ReadAll(io.LimitReader(stdin, (24<<10)+1))
			if e != nil {
				return e
			}
			input["materials"] = string(raw)
		}
		var result json.RawMessage
		if err = client.Mailbox(ctx, input, &result); err != nil {
			return err
		}
		_, err = stdout.Write(append(result, '\n'))
		return err
	}
	tasks, closeAll, err := harness.OpenTasks(ctx, *data, harness.Adapters{})
	if err != nil {
		return err
	}
	defer closeAll()
	materials := ""
	if *materialStdin {
		raw, e := io.ReadAll(io.LimitReader(stdin, (24<<10)+1))
		if e != nil {
			return e
		}
		materials = string(raw)
	}
	command := harness.MailboxCommand{Action: action, SpaceID: *space, Directory: *directory, Sample: *sample, Enabled: *enabled, ConversationID: *chat, Target: *target, Instructions: *instructions, Version: *version, RequestKey: *request, Hash: *confirm, Materials: materials}
	if action == "configure" {
		settings, e := tasks.MailboxConfiguration(ctx)
		if e != nil {
			return e
		}
		command.ExpectedRevision = &settings.Revision
	}
	result, err := tasks.MailboxCommand(ctx, command)
	if err != nil {
		return err
	}
	return writeJSON(stdout, result)
}
