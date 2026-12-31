package chatui

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/endview/freeagent/internal/apppaths"
	"github.com/endview/freeagent/internal/channelwire"
	"github.com/endview/freeagent/internal/harness"
	"github.com/endview/freeagent/internal/instancehost"
	"github.com/endview/freeagent/internal/postgres"
	"github.com/endview/freeagent/internal/webaccess"

	"github.com/endview/freeagent/internal/publicweb"
)

// Opt-in real browser acceptance. Unlike a mocked API transport this exercises
// the actual public route table, password, cookies and CSRF over isolated TLS.
func TestPublicSearchRealBrowser(t *testing.T) {
	runPublicBrowser(t, "browser-public-search.cjs", nil, nil)
}

func TestPublicLarkRealBrowser(t *testing.T) {
	runPublicBrowser(t, "browser-public-lark.cjs", nil, nil)
}

func TestPublicChannelPairingRealBrowser(t *testing.T) {
	runPublicBrowser(t, "browser-public-channel-pair.cjs", nil, func(f *publicFixture) {
		ui := f.ui
		k, err := ui.tasks.ChannelKeys().Add(harness.KeyInput{Name: "Weixin fixture", Protocol: "weixin", BaseURL: "https://ilinkai.weixin.qq.com", Source: "saved", Secret: []byte("synthetic-fixture")})
		if err != nil {
			t.Fatal(err)
		}
		conn := channelwire.Connection{ID: "weixin-main", Source: "weixin", Credential: k.ID, ApplicationID: "fixture@im.bot", Enabled: true}
		if code, _ := ui.request(t, "PATCH", "/api/channels", harness.ChannelsConfig{Connections: []channelwire.Connection{conn}}); code != 200 {
			t.Fatal(code)
		}
	})
}

func TestPublicSpacePermissionRealBrowser(t *testing.T) {
	runPublicBrowser(t, "browser-public-permission.cjs", harness.EchoModel{}, func(f *publicFixture) {
		_, err := f.ui.tasks.ConfigureRuntimePolicy(t.Context(), "", func(c *harness.Config) error {
			c.PublicWeb.MaxPermission = harness.PermissionAsk
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		chat := f.ui.create(t)
		t.Setenv("FREEAGENT_TEST_SPACE_CHAT", chat)
	})
}

func TestWebRecoveryAndDraftsRealBrowser(t *testing.T) {
	runPublicBrowser(t, "browser-web-recovery.cjs", harness.EchoModel{}, nil)
}

func TestPublicCoreCreationRealBrowser(t *testing.T) {
	t.Setenv(postgres.ServiceFileEnv, "") // Named instances require their own managed PostgreSQL.
	var m *instancehost.Manager
	workspaces := filepath.Join(t.TempDir(), "workspaces")
	runPublicBrowser(t, "browser-public-core-creation.cjs", nil, func(f *publicFixture) {
		m = &instancehost.Manager{CoreID: f.ui.tasks.CoreID(), Backend: instancehost.Runtime{}, AdminWorkspaceRoot: workspaces}
		f.ui.server.SetHostManagement(m)
	})
	const name = "browser-review"
	item, err := apppaths.FindInstance(name)
	if err != nil || !item.Named || item.CoreID == m.CoreID {
		t.Fatalf("expected independent named instance: %v", err)
	}
	cfg, err := harness.LoadConfig(item.DataDir)
	if err != nil || cfg.Workspace != filepath.Join(workspaces, name) || cfg.DefaultModel != "" || len(cfg.Models) != 0 {
		t.Fatalf("expected fresh instance in registered workspace with no inherited model: %v", err)
	}
	for _, path := range []string{item.KeysFile, filepath.Join(item.DataDir, "mailbox.json"), filepath.Join(item.DataDir, "engine.json")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("creation must not copy keys, pair or start an Owner: %v", err)
		}
	}
}

func TestPublicAdminSettingsRealBrowser(t *testing.T) {
	runPublicBrowser(t, "browser-public-admin-settings.cjs", nil, func(f *publicFixture) {
		ctx := t.Context()
		tasks := f.ui.tasks
		key, err := tasks.ChannelKeys().Add(harness.KeyInput{Name: "Isolated fixture Bot", Protocol: harness.KeyProtocolTelegram,
			BaseURL: "https://api.telegram.org", Source: harness.KeySourceSaved, Secret: []byte("1:fixture-credential-before-rotation")})
		if err != nil {
			t.Fatal(err)
		}
		_, err = tasks.ConfigureRuntimePolicy(ctx, "", func(c *harness.Config) error {
			c.Channels.Connections = []channelwire.Connection{{ID: "fixture", Source: "telegram", ApplicationID: "1", Credential: key.ID, Enabled: true}}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		bridge, err := harness.NewChannelBridge(tasks, f.ui.server.origin, "isolated-browser-fixture", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = bridge.Close() })
		control, err := tasks.Control()
		if err != nil {
			t.Fatal(err)
		}
		target := harness.ChannelTarget{Source: "telegram", ApplicationID: "1", ChatID: "7"}
		grant := harness.TelegramAccessChange{Target: target, Kind: "private", Enabled: true, Members: []string{"telegram:user:7"}}
		if _, err := control.ApplyDirectControlChange(ctx, harness.ControlTelegramAccess, grant, "", "cli"); err != nil {
			t.Fatal(err)
		}
		if _, err := tasks.ReceiveChannelText(ctx, harness.ChannelMessageSource{ChannelTarget: target, PersonID: "telegram:user:7", MessageID: "verify", Purpose: "request"}, "Fixture identity"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestPublicSearchApprovalRealBrowser(t *testing.T) {
	var calls atomic.Int32
	model := fixtureModel(func(context.Context, harness.ModelRequest, func(string)) (harness.ModelResponse, error) {
		n := calls.Add(1)
		if n%2 == 1 {
			arguments := json.RawMessage(`{"path":"approval.txt","content":"approved exactly once"}`)
			if n > 1 {
				arguments = json.RawMessage(`{"path":"not-approved.txt","content":"must not be written"}`)
			}
			return harness.ModelResponse{ToolCalls: []harness.ToolCall{{ID: "approval-file", Name: "file_create", Arguments: arguments}}}, nil
		}
		return harness.ModelResponse{Content: "Approval completed exactly once."}, nil
	})
	runPublicBrowser(t, "browser-public-approval.cjs", model, func(f *publicFixture) {
		_, err := f.ui.tasks.ConfigureRuntimePolicy(t.Context(), "", func(config *harness.Config) error {
			policy := webaccess.DefaultConfig()
			policy.Mode = "auto"
			config.WebSearch, config.Tools.Network = &policy, true
			config.PublicWeb.MaxPermission = harness.PermissionAsk
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := os.Stat(filepath.Join(f.ui.work, "not-approved.txt")); !os.IsNotExist(err) {
				t.Fatal("ending without a preview dispatched the pending write")
			}
		})
	})
	if calls.Load() != 3 {
		t.Fatalf("preview retry or reload replayed model: %d calls", calls.Load())
	}
}

func runPublicBrowser(t *testing.T, script string, model harness.ModelClient, configure func(*publicFixture)) {
	t.Helper()
	if os.Getenv("FREEAGENT_PUBLIC_SEARCH_BROWSER") != "1" {
		t.Skip("set FREEAGENT_PUBLIC_SEARCH_BROWSER=1 with Playwright installed")
	}
	server := httptest.NewUnstartedServer(nil)
	f := newPublicFixtureAt(t, model, "https://"+server.Listener.Addr().String())
	if configure != nil {
		configure(f)
	}
	server.Config.ConnContext = func(ctx context.Context, conn net.Conn) context.Context {
		return publicweb.ProxyConnectionContext(ctx, simulatedProxy{conn})
	}
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-FreeAgent-Client-IP", "127.0.0.1")
		r.Header.Set("X-FreeAgent-Proxy-Proto", "https")
		f.server.ServeHTTP(w, r)
	})
	server.StartTLS()
	defer server.Close()
	command := exec.CommandContext(t.Context(), "node", filepath.Join("scripts", script))
	command.Env = append(os.Environ(), "FREEAGENT_PUBLIC_SEARCH_ORIGIN="+server.URL)
	if script == "browser-public-channel-pair.cjs" {
		command.Env = append(command.Env, "FREEAGENT_QA_BOOT="+filepath.Join(f.ui.data, "channel-runtime", "weixin-main.json"))
	}
	if script == "browser-public-approval.cjs" {
		command.Env = append(command.Env, "FREEAGENT_PUBLIC_APPROVAL_CHAT="+f.ui.create(t))
	}
	if script == "browser-public-group.cjs" || script == "browser-public-search.cjs" {
		command.Env = append(command.Env, "FREEAGENT_TEST_LOCAL_ORIGIN="+f.ui.http.URL, "FREEAGENT_TEST_LOCAL_KEY="+f.ui.server.token)
	}
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("public browser acceptance: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}
