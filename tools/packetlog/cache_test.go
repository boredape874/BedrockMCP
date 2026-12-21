package main

import (
	"bytes"
	"crypto/aes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sandertv/gophertunnel/minecraft/protocol"
	"github.com/sandertv/gophertunnel/minecraft/protocol/packet"
)

const (
	testPack   = "11111111-2222-3333-4444-555555555555"
	contentKey = "abcdefghijklmnopqrstuvwxyz012345"
	fileKey    = "ZYXWVUTSRQPONMLKJIHGFEDCBA543210"
	itemPath   = "textures/item.png"
)

func encryptCFB8(t *testing.T, key string, plain []byte) []byte {
	t.Helper()
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	stream := append([]byte(key[:16]), make([]byte, len(plain))...)
	var out [16]byte
	for i, b := range plain {
		block.Encrypt(out[:], stream[i:i+16])
		stream[i+16] = b ^ out[0]
	}
	return stream[16:]
}

func encryptedContents(t *testing.T, key string, listed map[string]string) []byte {
	t.Helper()
	var content []map[string]string
	for path, k := range listed {
		content = append(content, map[string]string{"path": path, "key": k})
	}
	plain, err := json.Marshal(map[string]any{"version": 1, "content": content})
	if err != nil {
		t.Fatal(err)
	}
	header := make([]byte, 256)
	copy(header[4:], "\xfc\xb9\xcf\x9b")
	header[16] = byte(len(testPack))
	copy(header[17:], testPack)
	return append(header, encryptCFB8(t, key, plain)...)
}

func writeCache(t *testing.T, folder string, files map[string][]byte) string {
	t.Helper()
	root := t.TempDir()
	if _, err := writeFiles(files, filepath.Join(root, "resource", folder)); err != nil {
		t.Fatal(err)
	}
	return root
}

func writeEncryptedCache(t *testing.T) string {
	t.Helper()
	return writeEncryptedCacheAt(t, "hash=")
}

func writeEncryptedCacheAt(t *testing.T, folder string) string {
	t.Helper()
	return writeCache(t, folder, map[string][]byte{
		"manifest.json":             []byte(`{"header":{"name":"Test","uuid":"` + testPack + `","version":[1,0,0]}}`),
		"contents.json":             encryptedContents(t, contentKey, map[string]string{itemPath: fileKey, "manifest.json": ""}),
		itemPath:                    encryptCFB8(t, fileKey, []byte("item")),
		"subpacks/hd/contents.json": encryptedContents(t, contentKey, map[string]string{itemPath: fileKey}),
		"subpacks/hd/" + itemPath:   encryptCFB8(t, fileKey, []byte("hd item")),
	})
}

func offer(key string) fakePacket {
	return fakePacket{pk: &packet.ResourcePacksInfo{TexturePacks: []protocol.TexturePackInfo{
		{UUID: uuid.MustParse(testPack), Version: "1.0.0", ContentKey: key, ContentIdentity: testPack},
	}}}
}

func storeKeys(t *testing.T, keys ...string) string {
	t.Helper()
	store := filepath.Join(t.TempDir(), "BedrockMCP", "pack_keys.jsonl")
	for _, key := range keys {
		if err := runKeys(io.Discard, writeCapture(t, []fakePacket{offer(key)}), 0, 0, store); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func assertFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("%s: got %q, %v; want %q", path, got, err, want)
	}
}

func TestStoresEachOfferedKeyOnce(t *testing.T) {
	store := storeKeys(t, contentKey, contentKey, "")
	keys, err := loadKeys(store)
	if err != nil || len(keys) != 1 || keys[0].Key != contentKey || keys[0].Version != "1.0.0" {
		t.Fatalf("%d keys stored, %v", len(keys), err)
	}
}

func TestDecryptsCachedPackWithStoredKey(t *testing.T) {
	out := t.TempDir()
	if err := runCache(io.Discard, writeEncryptedCache(t), storeKeys(t, contentKey), "test", out, true); err != nil {
		t.Fatal(err)
	}
	pack := filepath.Join(out, testPack+"_1.0.0")
	assertFile(t, filepath.Join(pack, itemPath), "item")
	assertFile(t, filepath.Join(pack, "subpacks", "hd", itemPath), "hd item")
}

func TestDecryptsPackInsideWrapperFolder(t *testing.T) {
	out := t.TempDir()
	if err := runCache(io.Discard, writeEncryptedCacheAt(t, "hash=/Wrapper"), storeKeys(t, contentKey), testPack, out, true); err != nil {
		t.Fatal(err)
	}
	assertFile(t, filepath.Join(out, testPack+"_1.0.0", itemPath), "item")
}

func TestKeepsPlainRootFilesListedWithKey(t *testing.T) {
	manifest := `{"header":{"uuid":"` + testPack + `","version":[1,0,0]}}`
	root := writeCache(t, "hash=", map[string][]byte{
		"manifest.json": []byte(manifest),
		"pack_icon.png": []byte("icon"),
		"README.txt":    []byte("readme"),
		"contents.json": encryptedContents(t, contentKey, map[string]string{
			"manifest.json": fileKey, "pack_icon.png": fileKey, "README.txt": fileKey, "sounds/README.txt": fileKey,
		}),
		"sounds/README.txt": encryptCFB8(t, fileKey, []byte("sounds readme")),
	})
	out := t.TempDir()
	if err := runCache(io.Discard, root, storeKeys(t, contentKey), "", out, true); err != nil {
		t.Fatal(err)
	}
	pack := filepath.Join(out, testPack+"_1.0.0")
	assertFile(t, filepath.Join(pack, "manifest.json"), manifest)
	assertFile(t, filepath.Join(pack, "pack_icon.png"), "icon")
	assertFile(t, filepath.Join(pack, "README.txt"), "readme")
	assertFile(t, filepath.Join(pack, "sounds", "README.txt"), "sounds readme")
}

func TestFallsBackToOlderKey(t *testing.T) {
	out := t.TempDir()
	store := storeKeys(t, contentKey, strings.Repeat("x", 32))
	if err := runCache(io.Discard, writeEncryptedCache(t), store, "", out, true); err != nil {
		t.Fatal(err)
	}
	assertFile(t, filepath.Join(out, testPack+"_1.0.0", itemPath), "item")
}

func TestWritesNothingForPackWithoutUsableKey(t *testing.T) {
	for name, store := range map[string]string{
		"no key":    storeKeys(t),
		"wrong key": storeKeys(t, strings.Repeat("x", 32)),
	} {
		t.Run(name, func(t *testing.T) {
			out := t.TempDir()
			if err := runCache(io.Discard, writeEncryptedCache(t), store, "", out, true); err == nil {
				t.Fatal("extraction reported success")
			}
			if entries, _ := os.ReadDir(out); len(entries) != 0 {
				t.Fatalf("wrote %v", entries)
			}
		})
	}
}

func TestCopiesUnencryptedPack(t *testing.T) {
	root := writeCache(t, "plain=", map[string][]byte{
		"manifest.json": []byte("\xef\xbb\xbf" + `{"header":{"uuid":"` + testPack + `","version":"2.1.0"}}`),
		itemPath:        []byte("item"),
	})
	out := t.TempDir()
	if err := runCache(io.Discard, root, storeKeys(t), "", out, true); err != nil {
		t.Fatal(err)
	}
	assertFile(t, filepath.Join(out, testPack+"_2.1.0", itemPath), "item")
}

func TestCacheListingHidesKeys(t *testing.T) {
	var out bytes.Buffer
	if err := runCache(&out, writeEncryptedCache(t), storeKeys(t, contentKey), "", "", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "encrypted, key stored") || strings.Contains(out.String(), contentKey) {
		t.Fatal(out.String())
	}
}
