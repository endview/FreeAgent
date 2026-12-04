package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestProviderCopyIsIndependentAndReplayable(t *testing.T) {
	root := t.TempDir()
	source, target := NewKeyStore(filepath.Join(root, "source.json")), NewKeyStore(filepath.Join(root, "target.json"))
	const secret = "test-only-provider-copy-sentinel"
	const origin = "https://example.invalid/v1"
	p, err := source.Add(KeyInput{Name: "source", BaseURL: origin, Protocol: KeyProtocolOpenAICompatible, Source: KeySourceSaved, Secret: []byte(secret)})
	if err != nil {
		t.Fatal(err)
	}
	revision := ProviderCopyRevision(p)
	q, err := source.CopyProviderTo(target, p.ID, "onboard-test", revision)
	if err != nil {
		t.Fatal(err)
	}
	if q.ID == p.ID || q.BaseURL != p.BaseURL || q.Protocol != p.Protocol || q.Source != KeySourceSaved {
		t.Fatal("copy did not create independently bound profile")
	}
	if data, _ := json.Marshal(q); strings.Contains(string(data), secret) {
		t.Fatal("plaintext in projection")
	}
	retry, err := source.CopyProviderTo(target, p.ID, "onboard-test", revision)
	if err != nil || retry.ID != q.ID {
		t.Fatal("retry did not retain profile ID", err)
	}
	if _, err = source.Update(p.ID, KeyInput{Name: p.Name, BaseURL: p.BaseURL, Protocol: p.Protocol, Source: KeySourceSaved, Secret: []byte("test-only-rotation")}); err != nil {
		t.Fatal(err)
	}
	copy, err := target.Resolve(q.ID)
	if err != nil || copy.secret != secret {
		t.Fatal("source rotation changed destination")
	}
	if _, err = source.CopyProviderTo(target, p.ID, "stale", revision); err == nil {
		t.Fatal("accepted changed source")
	}
	t.Setenv("FREEAGENT_TEST_COPY_ENV", "")
	for _, mode := range []string{KeySourceEnv, KeySourceNone} {
		input := KeyInput{Name: mode, BaseURL: "http://127.0.0.1:12345/v1", Protocol: KeyProtocolOpenAICompatible, Source: mode}
		if mode == KeySourceEnv {
			input.EnvName = "FREEAGENT_TEST_COPY_ENV"
		}
		p, err := source.Add(input)
		if err != nil {
			t.Fatal(err)
		}
		out, err := source.CopyProviderTo(target, p.ID, "onboard-"+mode, ProviderCopyRevision(p))
		if err != nil || out.Source != mode || out.EnvName != input.EnvName {
			t.Fatal("reference-only copy failed", err)
		}
	}
}

func TestProviderCopyLinuxAdmission(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux permission contract")
	}
	dir := t.TempDir()
	if err := validateCopyParents(dir); err != nil {
		t.Skip("set TMPDIR to a private non-shared ancestor")
	}
	srcPath := filepath.Join(dir, "source.json")
	source := NewKeyStore(srcPath)
	targetPath := filepath.Join(dir, "target.json")
	target := NewKeyStore(targetPath)
	p, err := source.Add(KeyInput{Name: "source", BaseURL: "https://example.invalid/v1", Protocol: KeyProtocolOpenAICompatible, Source: KeySourceSaved, Secret: []byte("synthetic-provider-key")})
	if err != nil {
		t.Fatal(err)
	}
	assertReject := func(path *KeyStore) {
		t.Helper()
		if _, err := source.CopyProviderTo(path, p.ID, "copy", ProviderCopyRevision(p)); err == nil {
			t.Fatal("unsafe credential copy allowed")
		}
	}
	if err = os.Chmod(srcPath, 0644); err != nil {
		t.Fatal(err)
	}
	assertReject(target)
	if info, err := os.Stat(srcPath); err != nil || info.Mode().Perm() != 0644 {
		t.Fatal("unexpected permission change")
	}
	if _, err = os.Stat(targetPath); !os.IsNotExist(err) {
		t.Fatal("unexpected target write")
	}
	if err = os.Chmod(srcPath, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "linked.json")
	if err = os.Symlink(srcPath, link); err != nil {
		t.Fatal(err)
	}
	assertReject(NewKeyStore(link))
	if err = os.Mkdir(targetPath, 0700); err != nil {
		t.Fatal(err)
	}
	assertReject(target)
	other := filepath.Join(dir, "writable")
	if err = os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(other, 0770); err != nil {
		t.Fatal(err)
	}
	assertReject(NewKeyStore(filepath.Join(other, "keys.json")))
	out, err := source.CopyProviderTo(NewKeyStore(filepath.Join(dir, "safe.json")), p.ID, "copy", ProviderCopyRevision(p))
	if err != nil || out.ID == p.ID {
		t.Fatal("safe copy failed", err)
	}
}
