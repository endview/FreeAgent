package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/handoff"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/postgres"
)

func TestInstanceDualManagedOwners(t *testing.T) {
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv(postgres.ServiceFileEnv, "")
	bin, err := filepath.Abs("../../output/postgresql-runtime/windows-verified/postgresql/bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(bin, "pg_ctl.exe")); err != nil {
		t.Skip("Windows managed PostgreSQL fixture is unavailable")
	}
	t.Setenv(postgres.BinEnv, bin)
	secrets := make(chan string, 4)
	modelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secrets <- r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"local fixture answer"},"finish_reason":"stop"}]}`))
	}))
	defer modelServer.Close()
	type owned struct {
		tasks *harness.TaskService
		close func()
		owner *localOwner
		item  apppaths.Instance
	}
	var owners []owned
	for _, name := range []string{"alpha", "beta"} {
		work := filepath.Join(t.TempDir(), "reports")
		var output bytes.Buffer
		if err = runInstance(t.Context(), []string{"create", name, "--workspace", work}, &output, &output); err != nil {
			t.Fatal(err)
		}
		item, e := apppaths.FindInstance(name)
		if e != nil {
			t.Fatal(e)
		}
		keys := harness.NewKeyStore(item.KeysFile)
		view, e := keys.Add(harness.KeyInput{Name: name, Protocol: harness.KeyProtocolOpenAICompatible, BaseURL: modelServer.URL, Source: harness.KeySourceSaved, Secret: []byte("synthetic-" + name)})
		if e != nil {
			t.Fatal(e)
		}
		config := harness.DefaultConfig(work)
		config.Models = map[string]harness.ModelConfig{"fixture": {Provider: "openai-compatible", Key: view.ID, Model: "fixture"}}
		config.Providers = map[string]bool{view.ID: true}
		config.DefaultModel = "fixture"
		if e = harness.WriteConfig(item.DataDir, config); e != nil {
			t.Fatal(e)
		}
		tasks, closeAll, e := harness.OpenTasks(t.Context(), item.DataDir, harness.Adapters{})
		if e != nil {
			t.Fatal(e)
		}
		owner, e := startLocalOwner(t.Context(), tasks, item.DataDir, 0, false)
		if e != nil {
			closeAll()
			t.Fatal(e)
		}
		owners = append(owners, owned{tasks, closeAll, owner, item})
		t.Cleanup(func() { owner.Close(); closeAll() })
	}
	for _, o := range owners {
		chat, e := o.tasks.NewConversation(t.Context(), "local")
		if e != nil {
			t.Fatal(e)
		}
		result, e := o.tasks.Submit(t.Context(), chat.ID, "fixture", "hello")
		if e != nil || result.Run.Status != "completed" {
			t.Fatal(result.Run.Status, e)
		}
	}
	if a, b := <-secrets, <-secrets; a != "Bearer synthetic-alpha" || b != "Bearer synthetic-beta" {
		t.Fatal("instance key routing failed")
	}
	A, B := owners[0], owners[1]
	wrong, err := handoff.NewInteractiveClient(B.owner.publish.Info, A.owner.publish.ChatSecret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = wrong.State(t.Context()); err == nil {
		t.Fatal("A capability authenticated to B")
	}
	if err = B.owner.Close(); err != nil {
		t.Fatal(err)
	}
	B.close()
	chat, err := A.tasks.NewConversation(t.Context(), "after B stop")
	if err != nil {
		t.Fatal(err)
	}
	result, err := A.tasks.Submit(context.Background(), chat.ID, "after-stop", "still running")
	if err != nil || result.Run.Status != "completed" {
		t.Fatal(result.Run.Status, err)
	}
	for _, item := range []apppaths.Instance{A.item, B.item} {
		files, e := harness.NewFileTools(A.tasks.Config().Workspace, A.item.DataDir)
		if e != nil {
			t.Fatal(e)
		}
		prepared, e := files.PrepareWithPolicy(t.Context(), harness.ToolCall{Name: "file_read", Arguments: []byte(`{"path":"` + filepath.ToSlash(filepath.Join(item.DataDir, "postgres.json")) + `"}`)}, harness.FileAccessPolicy{ComputerFiles: true, ComputerRoots: []string{root}})
		if e == nil {
			if prepared.Execute != nil {
				_, e = prepared.Execute(t.Context())
			}
		}
		files.Close()
		if e == nil {
			t.Fatal("private instance data readable")
		}
	}
}

func TestInstanceScopeKeyCommandsAndCopiedIdentity(t *testing.T) {
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv(apppaths.KeysFileEnv, filepath.Join(root, "default-keys.json"))
	data := filepath.Join(root, "outside-private-root", "state")
	if err := os.MkdirAll(data, 0700); err != nil {
		t.Fatal(err)
	}
	c := postgres.Connection{CoreID: "synthetic-core", Host: "127.0.0.1", Port: 5432, User: "fixture", Password: "synthetic", Database: "fixture"}
	if err := postgres.Write(filepath.Join(data, postgres.ConfigFile), c); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	keys := filepath.Join(root, "separate-keys.json")
	if _, err := apppaths.RegisterInstance(apppaths.Instance{CoreID: c.CoreID, DataDir: data, KeysFile: keys}); err != nil {
		t.Fatal(err)
	}
	t.Setenv(apppaths.DataDirEnv, data)
	for _, args := range [][]string{{"key", "list", "--data-dir=" + data}, {"key", "list", "-data-dir", data}, {"key", "list"}} {
		restore, err := scopeInstance(args)
		if err != nil {
			t.Fatal(err)
		}
		if os.Getenv(apppaths.KeysFileEnv) != keys {
			t.Fatal("wrong key route")
		}
		restore()
	}
	if err := validateDiscoveredInstance(data, handoff.EngineInfo{CoreID: "wrong-core"}); err == nil {
		t.Fatal("wrong discovery accepted")
	}
	clone := filepath.Join(root, "copied-state")
	if err := os.MkdirAll(clone, 0700); err != nil {
		t.Fatal(err)
	}
	if err := postgres.Write(filepath.Join(clone, postgres.ConfigFile), c); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clone, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if restore, err := scopeInstance([]string{"key", "list", "--data-dir=" + clone}); err == nil {
		restore()
		t.Fatal("copied identity reached key command")
	}
	if restore, err := scopeInstance([]string{"doctor", "--data-dir", clone}); err == nil {
		restore()
		t.Fatal("doctor accepted a copied identity")
	} else if !strings.Contains(err.Error(), "duplicate core identity") {
		t.Fatal(err)
	}
}
