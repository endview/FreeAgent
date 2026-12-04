package apppaths

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func isolateInstances(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	return root
}

func TestInstanceRegistryIdentityAndCredentials(t *testing.T) {
	root := isolateInstances(t)
	a := Instance{Name: "alpha", CoreID: "aaaaaaaa", DataDir: filepath.Join(root, "a"), KeysFile: filepath.Join(root, "a.keys")}
	if _, err := RegisterInstance(a); err != nil {
		t.Fatal(err)
	}
	if _, err := RegisterInstance(a); err != nil {
		t.Fatal(err)
	}
	clone := a
	clone.DataDir = filepath.Join(root, "copy")
	if _, err := RegisterInstance(clone); err == nil {
		t.Fatal("copied identity accepted")
	}
	clone = a
	clone.CoreID = "bbbbbbbb"
	if _, err := RegisterInstance(clone); err == nil {
		t.Fatal("directory identity changed")
	}
	clone = a
	clone.KeysFile = filepath.Join(root, "other.keys")
	if _, err := RegisterInstance(clone); err == nil {
		t.Fatal("credential path changed")
	}
	t.Setenv(KeysFileEnv, filepath.Join(root, "unrelated.keys"))
	if key, err := KeysFileFor(a.DataDir); err != nil || key != a.KeysFile {
		t.Fatalf("wrong credential path %q %v", key, err)
	}
}

func TestInstanceMissingIndexRefusesCredentialFallback(t *testing.T) {
	root := isolateInstances(t)
	base, err := InstanceDirectory("alpha")
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(base, DataFormat)
	if err = os.MkdirAll(data, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(data, "postgres.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(KeysFileEnv, filepath.Join(root, "unrelated.json"))
	if _, err = KeysFileFor(data); err == nil {
		t.Fatal("named instance fell back to unrelated credentials")
	}
}

func TestInstanceRegistryConcurrentClone(t *testing.T) {
	root := isolateInstances(t)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, name := range []string{"alpha", "beta"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			_, err := RegisterInstance(Instance{Name: name, CoreID: "same", DataDir: filepath.Join(root, name), KeysFile: filepath.Join(root, name, "keys.json")})
			errs <- err
		}(name)
	}
	wg.Wait()
	close(errs)
	ok := 0
	for err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("accepted %d copies", ok)
	}
}

func TestInstanceRegistryCorruptionFailsClosed(t *testing.T) {
	isolateInstances(t)
	path, err := instanceIndexPath()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte(`{"version":1,"instances":[`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Instances(); err == nil {
		t.Fatal("damaged registry accepted")
	}
	if _, err = RegisteredPrivatePaths(); err == nil {
		t.Fatal("private paths failed open")
	}
}

func TestInstanceNamesStayPrivate(t *testing.T) {
	root := isolateInstances(t)
	for _, name := range []string{"../escape", "default", "A", "a/b", ""} {
		if _, err := InstanceDirectory(name); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	path, err := InstanceDirectory("reports")
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(root, "FreeAgent", "instances", "reports") {
		t.Fatalf("unexpected path %s", path)
	}
}
