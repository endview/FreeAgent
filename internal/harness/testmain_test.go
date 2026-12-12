package harness

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/endview/freeagent/internal/apppaths"
)

var suiteConfigRoot string

// TestMain points the default keys file at a temporary directory so no test
// can read or write the user's real keys.
func TestMain(m *testing.M) {
	for _, arg := range os.Args[1:] {
		if arg == "--freeagent-scheduled-helper" {
			os.Exit(runScheduledHelper())
		}
		if arg == "--freeagent-extension-helper" {
			os.Exit(runExtensionHelper())
		}
		if arg == "--freeagent-extension-host-helper" {
			os.Exit(runExtensionHostHelper())
		}
	}
	dir, err := os.MkdirTemp("", "freeagent-harness-keys-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	suiteConfigRoot = dir
	_ = os.Setenv(apppaths.KeysFileEnv, filepath.Join(dir, "keys.json"))
	_ = os.Setenv("XDG_CONFIG_HOME", dir)
	_ = os.Setenv("APPDATA", dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// testEchoConfig is the configuration most tests used before DefaultConfig
// stopped shipping a model.
func testEchoConfig(workspace string) Config {
	config := DefaultConfig(workspace)
	// Failure fixtures exercise a single dispatch; recovery has its own tests.
	config.ModelRetries = 0
	config.Models = map[string]ModelConfig{"default": {Provider: "echo"}}
	config.DefaultModel = "default"
	return config
}

func testKeyStore(t *testing.T) *KeyStore {
	t.Helper()
	return NewKeyStore(filepath.Join(t.TempDir(), "keys.json"))
}

// Restore continuity fixtures model recovery on an independent host. A copied
// identity must not start alongside the registered source on the same host;
// TestCopiedCoreCannotOpenBeforeRecovery separately enforces that boundary.
func independentRestoreHost(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	t.Setenv("XDG_CONFIG_HOME", root)
}
func openRestoredTestStore(t *testing.T, ctx context.Context, data string) (*Store, error) {
	t.Helper()
	independentRestoreHost(t)
	return OpenStore(ctx, data)
}
func openRestoredTestTasks(t *testing.T, ctx context.Context, data string, a Adapters) (*TaskService, func(), error) {
	t.Helper()
	independentRestoreHost(t)
	return OpenTasks(ctx, data, a)
}

// Execution fixtures explicitly opt in; product defaults remain disabled.
func enableTestProviders(config *Config) {
	if config.Providers == nil {
		config.Providers = map[string]bool{}
	}
	for _, model := range config.Models {
		if model.Key != "" {
			config.Providers[model.Key] = true
		}
	}
}

// mustResolved wraps NewResolvedKey for fixtures whose address is known good.
func mustResolved(key ResolvedKey, err error) ResolvedKey {
	if err != nil {
		panic(err)
	}
	return key
}

// keyedClient resolves config.Key the way a dispatch does and builds the client.
func keyedClient(t *testing.T, config ModelConfig, keys *KeyStore, httpClient *http.Client) *OpenAICompatibleClient {
	t.Helper()
	key, err := keys.Resolve(config.Key)
	if err != nil {
		t.Fatal(err)
	}
	client, err := NewOpenAICompatibleClient(config, key, httpClient)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

var testProfileCount atomic.Int64

// addTestProfile adds a uniquely named profile and returns its id.
func addTestProfile(t *testing.T, keys *KeyStore, base, source, env, secret string) string {
	t.Helper()
	view, err := keys.Add(KeyInput{
		Name: fmt.Sprintf("test profile %d", testProfileCount.Add(1)), BaseURL: base,
		Source: source, EnvName: env, Secret: []byte(secret),
	})
	if err != nil {
		t.Fatal(err)
	}
	return view.ID
}
