package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

type packKey struct {
	UUID     string    `json:"uuid"`
	Version  string    `json:"version"`
	Identity string    `json:"content_identity,omitempty"`
	Key      string    `json:"key"`
	Seen     time.Time `json:"seen"`
}

func (k packKey) samePackAndKey(other packKey) bool {
	return k.UUID == other.UUID && k.Version == other.Version && k.Identity == other.Identity && k.Key == other.Key
}

func defaultKeyStore() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "BedrockMCP", "pack_keys.jsonl")
}

func loadKeys(path string) ([]packKey, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var keys []packKey
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		var k packKey
		if json.Unmarshal(lines.Bytes(), &k) == nil && k.Key != "" {
			keys = append(keys, k)
		}
	}
	return keys, lines.Err()
}

func offeredKeys(c *capture, from, to uint64) ([]packKey, error) {
	d := newDecoder()
	var keys []packKey
	err := c.entries(from, to, func(e entry) bool {
		if e.outbound() || e.ID != int16(packet.IDResourcePacksInfo) {
			return true
		}
		b, err := c.read(e)
		if err != nil {
			return true
		}
		info, ok := d.decode(e.ID, b.Body, false).Packet.(*packet.ResourcePacksInfo)
		if !ok {
			return true
		}
		for _, tp := range info.TexturePacks {
			if tp.ContentKey != "" {
				keys = append(keys, packKey{UUID: tp.UUID.String(), Version: tp.Version, Identity: tp.ContentIdentity, Key: tp.ContentKey})
			}
		}
		return true
	})
	return keys, err
}

// The release and Preview clients share the store, so keys are only appended.
func runKeys(w io.Writer, c *capture, from, to uint64, store string) error {
	offered, err := offeredKeys(c, from, to)
	if err != nil {
		return err
	}
	known, err := loadKeys(store)
	if err != nil {
		return err
	}
	var added []byte
	count := 0
	for _, k := range offered {
		if containsKey(known, k) {
			continue
		}
		k.Seen = time.Now().UTC().Truncate(time.Second)
		line, err := json.Marshal(k)
		if err != nil {
			return err
		}
		added = append(append(added, line...), '\n')
		known = append(known, k)
		count++
	}
	if count > 0 {
		if err := appendFile(store, added); err != nil {
			return err
		}
	}
	fmt.Fprintf(w, "%d content keys offered, %d new in %s\n", len(offered), count, store)
	return nil
}

func containsKey(keys []packKey, k packKey) bool {
	for _, known := range keys {
		if known.samePackAndKey(k) {
			return true
		}
	}
	return false
}

func appendFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

// Keys that may open the pack: the same version first, then the newest.
func keysFor(keys []packKey, uuid, version, identity string) []packKey {
	var out []packKey
	for i := len(keys) - 1; i >= 0; i-- {
		k := keys[i]
		if k.UUID == uuid || (identity != "" && k.Identity == identity) {
			out = append(out, k)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Version == version && out[b].Version != version })
	return out
}
