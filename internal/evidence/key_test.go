package evidence

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Audit B-08: of several first uses, exactly one creates the key and all of
// them end up with it.
func TestConcurrentFirstUseYieldsOneKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys", "signing.key")
	const n = 16
	keys := make([][]byte, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			k, err := LoadOrCreateKey(path)
			keys[i], errs[i] = k, err
		}(i)
	}
	wg.Wait()
	onDisk, err := LoadOrCreateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range keys {
		if errs[i] != nil {
			t.Fatalf("caller %d: %v", i, errs[i])
		}
		if !bytes.Equal(keys[i], onDisk) {
			t.Fatalf("caller %d signed with a key that is not the stored one", i)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("temporary files were left behind: %v", entries)
	}
}

func TestMalformedKeyIsAnErrorNotANewKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signing.key")
	if err := os.WriteFile(path, []byte("not a key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateKey(path); err == nil {
		t.Fatal("a malformed key must not be replaced silently")
	}
}
