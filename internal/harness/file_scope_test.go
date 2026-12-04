package harness

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExternalFileScopeUsesAuthorizedRootForAllFileOperations(t *testing.T) {
	_, tools, _ := testHarness(t, EchoModel{})
	external := t.TempDir()
	file := filepath.Join(external, "notes", "todo.txt")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	policy := FileAccessPolicy{ComputerFiles: true, ComputerRoots: []string{external}}

	prepared, err := tools.PrepareWithPolicy(t.Context(), makeCall("read", "file_read", map[string]any{
		"path": file,
	}), policy)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.workspaceFile || len(prepared.Items) != 1 || prepared.Items[0].Target != filepath.Clean(file) {
		t.Fatalf("read scope unexpectedly requested workspace approval: %+v", prepared)
	}
	result, err := prepared.Execute(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.release()
	var read struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(result.Content), &read); err != nil || read.Path != filepath.Clean(file) || read.Content != "one\ntwo\n" {
		t.Fatalf("external read=%+v err=%v result=%+v", read, err, result)
	}

	prepared, err = tools.PrepareWithPolicy(t.Context(), makeCall("edit", "file_edit", map[string]any{
		"path": file, "expected_sha256": contentHash([]byte("one\ntwo\n")), "old_text": "two", "new_text": "three",
	}), policy)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.workspaceFile || prepared.Items[0].Target != filepath.Clean(file) || !strings.Contains(prepared.Preview, filepath.Clean(file)) {
		t.Fatalf("external edit preview=%+v", prepared)
	}
	if _, err := prepared.Execute(t.Context()); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	if err != nil || string(raw) != "one\nthree\n" {
		t.Fatalf("external edit raw=%q err=%v", raw, err)
	}

	created := filepath.Join(external, "created.txt")
	prepared, err = tools.PrepareWithPolicy(t.Context(), makeCall("create", "file_create", map[string]any{
		"path": created, "content": "created",
	}), policy)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prepared.Execute(t.Context()); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(created); err != nil || string(raw) != "created" {
		t.Fatalf("external create raw=%q err=%v", raw, err)
	}

	batch := filepath.Join(external, "batch.txt")
	if err := os.WriteFile(batch, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	prepared, err = tools.PrepareWithPolicy(t.Context(), makeCall("batch", "file_batch_edit", map[string]any{
		"changes": []map[string]any{
			{"operation": "edit", "path": batch, "expected_sha256": contentHash([]byte("before")), "old_text": "before", "new_text": "after"},
			{"operation": "create", "path": filepath.Join(external, "batch-created.txt"), "content": "yes"},
		},
	}), policy)
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared.Items) != 2 || prepared.Items[0].Target != filepath.Clean(batch) {
		t.Fatalf("external batch preview=%+v", prepared.Items)
	}
	if _, err := prepared.Execute(t.Context()); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(batch); err != nil || string(raw) != "after" {
		t.Fatalf("external batch edit raw=%q err=%v", raw, err)
	}

	for _, test := range []struct {
		name   string
		policy FileAccessPolicy
		want   error
	}{
		{name: "disabled", policy: FileAccessPolicy{ComputerRoots: []string{external}}, want: ErrComputerFilesDisabled},
		{name: "outside", policy: policy, want: ErrPathNotAllowed},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := file
			if test.name == "outside" {
				target = filepath.Join(t.TempDir(), "outside.txt")
				if err := os.WriteFile(target, []byte("outside"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := tools.PrepareWithPolicy(t.Context(), makeCall("read", "file_read", map[string]string{"path": target}), test.policy)
			if !errors.Is(err, test.want) {
				t.Fatalf("err=%v want=%v", err, test.want)
			}
		})
	}
}

func TestExternalFileScopeAllowsAnAuthorizedFileRoot(t *testing.T) {
	_, files, workspace := testHarness(t, EchoModel{})
	external := t.TempDir()
	path := filepath.Join(external, "note.txt")
	if err := os.WriteFile(path, []byte("authorized"), 0o600); err != nil {
		t.Fatal(err)
	}
	policy := FileAccessPolicy{ComputerFiles: true, ComputerRoots: []string{path}, Scope: FileScopeWorkspacePlusAllowedRoots}
	prepared, err := files.PrepareWithPolicy(t.Context(), makeCall("file", "file_read", map[string]string{"path": path}), policy)
	if err != nil {
		t.Fatal(err)
	}
	result, err := prepared.Execute(t.Context())
	if err != nil || !strings.Contains(result.Content, "authorized") {
		t.Fatalf("file root result=%+v err=%v workspace=%s", result, err, workspace)
	}
}

func TestSelectedRootsIncludesWorkspaceForAbsolutePaths(t *testing.T) {
	_, tools, workspace := testHarness(t, EchoModel{})
	file := filepath.Join(workspace, "absolute.txt")
	if err := os.WriteFile(file, []byte("workspace"), 0o600); err != nil {
		t.Fatal(err)
	}
	prepared, err := tools.PrepareWithPolicy(t.Context(), makeCall("absolute", "file_read", map[string]string{"path": file}), FileAccessPolicy{
		ComputerFiles: true, Scope: FileScopeSelectedRoots,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.release()
	result, err := prepared.Execute(t.Context())
	if err != nil || result.IsError || !strings.Contains(result.Content, "workspace") {
		t.Fatalf("absolute workspace result=%+v err=%v", result, err)
	}
}

func TestExternalFileScopeRejectsLinksAndProtectedData(t *testing.T) {
	_, tools, _ := testHarness(t, EchoModel{})
	external := t.TempDir()
	data := tools.dataDir
	if _, err := tools.PrepareWithPolicy(context.Background(), makeCall("data", "file_read", map[string]string{"path": data}), FileAccessPolicy{ComputerFiles: true, ComputerRoots: []string{filepath.Dir(data)}}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("data path err=%v", err)
	}
	link := filepath.Join(external, "link.txt")
	if err := os.Symlink(filepath.Join(external, "missing.txt"), link); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
	_, err := tools.PrepareWithPolicy(t.Context(), makeCall("link", "file_read", map[string]string{"path": link}), FileAccessPolicy{ComputerFiles: true, ComputerRoots: []string{external}})
	if err == nil || !strings.Contains(err.Error(), "links") {
		t.Fatalf("link was accepted: %v", err)
	}
}

func TestBrokerAllAllowsParentRootButProtectsHarnessAndBlockedSubtrees(t *testing.T) {
	_, tools, _ := testHarness(t, EchoModel{})
	external := t.TempDir()
	file := filepath.Join(external, "allowed.txt")
	blocked := filepath.Join(external, "blocked")
	if err := os.MkdirAll(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("broker"), 0o600); err != nil {
		t.Fatal(err)
	}
	blockedFile := filepath.Join(blocked, "secret.txt")
	if err := os.WriteFile(blockedFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	policy := FileAccessPolicy{ComputerFiles: true, Scope: FileScopeBrokerAll, BlockedPaths: []string{blocked}}
	prepared, err := tools.PrepareWithPolicy(t.Context(), makeCall("read", "file_read", map[string]string{"path": file}), policy)
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.release()
	result, err := prepared.Execute(t.Context())
	if err != nil || result.IsError || !strings.Contains(result.Content, "broker") {
		t.Fatalf("broker read result=%+v err=%v", result, err)
	}
	if _, err := tools.PrepareWithPolicy(t.Context(), makeCall("blocked", "file_read", map[string]string{"path": blockedFile}), policy); !errors.Is(err, ErrPathBlocked) {
		t.Fatalf("blocked path err=%v", err)
	}
	if _, err := tools.PrepareWithPolicy(t.Context(), makeCall("data", "file_read", map[string]string{"path": tools.dataDir}), policy); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("data path err=%v", err)
	}
}

func TestComputerRootMayContainDataDirectoryParent(t *testing.T) {
	_, tools, _ := testHarness(t, EchoModel{})
	parent := filepath.Dir(tools.dataDir)
	if err := validateComputerRoots(t.Context(), tools.dataDir, []string{parent}); err != nil {
		t.Fatalf("parent root rejected: %v", err)
	}
	if err := validateComputerRoots(t.Context(), tools.dataDir, []string{tools.dataDir}); !errors.Is(err, ErrProtectedPath) {
		t.Fatalf("data root err=%v", err)
	}
}

func TestExternalFileReadPermissionMatrix(t *testing.T) {
	service, tools, workspace := testHarness(t, EchoModel{})
	external := t.TempDir()
	for _, root := range []string{workspace, external} {
		if err := os.WriteFile(filepath.Join(root, "read.txt"), []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, scope := range []struct {
		name string
		file string
		dir  string
		rule FileAccessPolicy
	}{
		{"workspace", "read.txt", ".", FileAccessPolicy{Scope: FileScopeWorkspace}},
		{"legacy_external", filepath.Join(external, "read.txt"), external, FileAccessPolicy{ComputerFiles: true, ComputerRoots: []string{external}}},
	} {
		for _, call := range []ToolCall{
			makeCall("read", "file_read", map[string]string{"path": scope.file}),
			makeCall("search", "file_search", map[string]string{"path": scope.dir, "query": "fixture"}),
		} {
			t.Run(scope.name+"/"+call.Name, func(t *testing.T) {
				prepared, err := tools.PrepareWithPolicy(t.Context(), call, scope.rule)
				if err != nil {
					t.Fatal(err)
				}
				if prepared.release != nil {
					defer prepared.release()
				}
				if prepared.Effect != EffectRead {
					t.Fatalf("%s effect=%v", call.Name, prepared.Effect)
				}
				for _, mode := range []PermissionMode{PermissionAsk, PermissionWorkspace, PermissionFull} {
					service.permission = &PermissionSelection{Mode: mode, Source: "turn", ComputerFiles: scope.rule.ComputerFiles, ComputerRoots: scope.rule.ComputerRoots}
					want := scope.name == "legacy_external" && mode == PermissionAsk
					if got := service.needsApproval(prepared); got != want {
						t.Errorf("mode=%s needsApproval=%t want=%t", mode, got, want)
					}
				}
			})
		}
	}
}

// Cancel the actual built-in read after dispatch, without cancelling the model Run.
type cancelledReportReads struct{ *FileTools }

func (f cancelledReportReads) Prepare(ctx context.Context, call ToolCall) (PreparedTool, error) {
	p, err := f.FileTools.Prepare(ctx, call)
	if err != nil || (call.Name != "file_read" && call.Name != "file_search") {
		return p, err
	}
	execute := p.Execute
	p.Execute = func(ctx context.Context) (ToolResult, error) {
		readCtx, cancel := context.WithCancel(ctx)
		cancel()
		return execute(readCtx)
	}
	return p, nil
}

func TestBuiltinReportReadFailuresDoNotCreateUnresolvedEffects(t *testing.T) {
	calls := 0
	core, files, workspace := testHarness(t, modelFunc(func(_ context.Context, request ModelRequest, _ func(string)) (ModelResponse, error) {
		calls++
		if calls == 1 {
			return ModelResponse{ToolCalls: []ToolCall{
				makeCall("read", "file_read", map[string]string{"path": "report.txt"}),
				makeCall("search", "file_search", map[string]string{"path": ".", "query": "evidence"}),
			}}, nil
		}
		if calls != 2 || request.Purpose != "" {
			t.Fatalf("unexpected model call %d (%s)", calls, request.Purpose)
		}
		return ModelResponse{Content: "Evidence unavailable."}, nil
	}))
	if err := os.WriteFile(filepath.Join(workspace, "report.txt"), []byte("evidence"), 0o600); err != nil {
		t.Fatal(err)
	}
	core.Tools = cancelledReportReads{files}
	chat := conversation(t, core)
	result, err := core.Run(t.Context(), chat, "cancelled-reads", "Read the fixture report.")
	if err != nil || result.Run.Status != "completed" || calls != 2 {
		t.Fatalf("run status=%s calls=%d err=%v", result.Run.Status, calls, err)
	}
	attempts, err := core.Store.ListAttempts(t.Context(), result.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, attempt := range attempts {
		if attempt.Kind != "tool" {
			continue
		}
		var tr ToolResult
		if err := json.Unmarshal([]byte(attempt.ResponseJSON), &tr); err != nil {
			t.Fatal(err)
		}
		if attempt.Status != "finished" || !tr.IsError || tr.Outcome == nil || !tr.Outcome.Dispatched || !tr.Outcome.CompletionKnown {
			t.Fatalf("call %s: status=%s outcome=%+v", attempt.CallID, attempt.Status, tr.Outcome)
		}
		seen[attempt.CallID] = true
	}
	if len(seen) != 2 || !seen["read"] || !seen["search"] {
		t.Fatalf("missing read outcomes: %v", seen)
	}
	if pending, err := NewTaskService(core).Unresolved(t.Context(), chat, 0); err != nil || len(pending) != 0 {
		t.Fatalf("unexpected unresolved records: %d, err=%v", len(pending), err)
	}
}
