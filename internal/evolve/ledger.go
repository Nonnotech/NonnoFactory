package evolve

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Entry kinds.
const (
	KindExperiment = "experiment"
	KindApproval   = "approval"
	KindRollback   = "rollback"
)

// Entry is one line of the ledger. Entries are only ever appended. Each one
// names the hash of the line before it and is signed, so removing, editing
// or reordering an entry breaks every entry after it.
type Entry struct {
	Seq       int             `json:"seq"`
	Prev      string          `json:"prev"` // sha256 of the previous line, "" for the first
	Kind      string          `json:"kind"`
	Body      json.RawMessage `json:"body"`
	KeyID     string          `json:"key_id"`
	PublicKey string          `json:"public_key"`
	Sig       string          `json:"sig"`
}

func lineHash(line []byte) string {
	sum := sha256.Sum256(line)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func keyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func signedBytes(seq int, prev, kind string, body []byte) []byte {
	return []byte(fmt.Sprintf("nonnofactory-evolution-v1 %d %s %s %d ", seq, prev, kind, len(body)) + string(body))
}

// ReadLedger returns the entries of the ledger at path after checking the
// whole chain: sequence, links and signatures. A missing file is an empty
// ledger.
func ReadLedger(path string) ([]Entry, error) {
	entries, _, err := readLedger(path)
	return entries, err
}

// readLedger also returns the hash of the last line, which the next entry
// must name.
func readLedger(path string) ([]Entry, string, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	var out []Entry
	prev := ""
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		line := append([]byte{}, sc.Bytes()...)
		if len(bytes.TrimSpace(line)) == 0 {
			return nil, "", fmt.Errorf("ledger: empty line after entry %d", len(out))
		}
		var e Entry
		dec := json.NewDecoder(bytes.NewReader(line))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&e); err != nil {
			return nil, "", fmt.Errorf("ledger: entry %d: %w", len(out)+1, err)
		}
		if e.Seq != len(out)+1 {
			return nil, "", fmt.Errorf("ledger: entry %d has sequence number %d", len(out)+1, e.Seq)
		}
		if e.Prev != prev {
			return nil, "", fmt.Errorf("ledger: entry %d does not follow the entry before it; the ledger was edited", e.Seq)
		}
		pub, err := base64.StdEncoding.Strict().DecodeString(e.PublicKey)
		if err != nil || len(pub) != ed25519.PublicKeySize || keyID(pub) != e.KeyID {
			return nil, "", fmt.Errorf("ledger: entry %d has a malformed key", e.Seq)
		}
		sig, err := base64.StdEncoding.Strict().DecodeString(e.Sig)
		if err != nil || !ed25519.Verify(pub, signedBytes(e.Seq, e.Prev, e.Kind, e.Body), sig) {
			return nil, "", fmt.Errorf("ledger: the signature of entry %d does not match its content", e.Seq)
		}
		out = append(out, e)
		prev = lineHash(line)
	}
	return out, prev, sc.Err()
}

// Append adds one entry to the ledger at path and returns it. The existing
// ledger is verified first; a damaged ledger is never extended.
func Append(path, kind string, body any, key ed25519.PrivateKey) (Entry, error) {
	entries, prev, err := readLedger(path)
	if err != nil {
		return Entry{}, err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return Entry{}, err
	}
	pub := key.Public().(ed25519.PublicKey)
	e := Entry{
		Seq: len(entries) + 1, Prev: prev, Kind: kind, Body: raw,
		KeyID: keyID(pub), PublicKey: base64.StdEncoding.EncodeToString(pub),
	}
	e.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(key, signedBytes(e.Seq, e.Prev, e.Kind, e.Body)))
	line, err := json.Marshal(e)
	if err != nil {
		return Entry{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return Entry{}, err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return Entry{}, err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return Entry{}, err
	}
	return e, f.Close()
}
