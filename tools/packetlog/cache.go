package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type cachedPack struct {
	dir, uuid, version, name string
	identity                 string
	encrypted                bool
}

func (p cachedPack) id() string { return p.uuid + "_" + p.version }

func (p cachedPack) matches(filter string) bool {
	return filter == "" || matchesAny(p.id()+" "+p.name+" "+filepath.Base(p.dir), splitList(filter))
}

func defaultPackCache() string {
	return filepath.Join(os.TempDir(), "Minecraft Bedrock", "minecraftpe", "packcache")
}

func listCache(root string) ([]cachedPack, error) {
	entries, err := os.ReadDir(filepath.Join(root, "resource"))
	if err != nil {
		return nil, err
	}
	var packs []cachedPack
	for _, e := range entries {
		if e.IsDir() {
			packs = append(packs, readCachedPack(filepath.Join(root, "resource", e.Name())))
		}
	}
	return packs, nil
}

// A server's archive may hold the pack inside one top-level folder, which the client keeps.
func packRoot(dir string) string {
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err == nil {
		return dir
	}
	entries, err := os.ReadDir(dir)
	if err == nil && len(entries) == 1 && entries[0].IsDir() {
		return filepath.Join(dir, entries[0].Name())
	}
	return dir
}

func readCachedPack(cached string) cachedPack {
	dir := packRoot(cached)
	p := cachedPack{dir: dir, uuid: "unknown", version: filepath.Base(cached)}
	if listing, err := os.ReadFile(filepath.Join(dir, "contents.json")); err == nil && encryptedListing(listing) {
		p.encrypted = true
		p.identity = listingIdentity(listing)
		p.uuid = p.identity
	}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return p
	}
	var manifest struct {
		Header struct {
			Name    string          `json:"name"`
			UUID    string          `json:"uuid"`
			Version json.RawMessage `json:"version"`
		} `json:"header"`
	}
	if json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &manifest) != nil || manifest.Header.UUID == "" {
		return p
	}
	p.name = manifest.Header.Name
	p.uuid = strings.ToLower(manifest.Header.UUID)
	p.version = versionString(manifest.Header.Version)
	return p
}

func versionString(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var parts []json.Number
	if json.Unmarshal(raw, &parts) != nil {
		return string(raw)
	}
	numbers := make([]string, len(parts))
	for i, n := range parts {
		numbers[i] = n.String()
	}
	return strings.Join(numbers, ".")
}

func runCache(w io.Writer, root, store, filter, outDir string, extract bool) error {
	packs, err := listCache(root)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no pack cache in %s; the client creates it when it downloads a server's packs", root)
	}
	if err != nil {
		return err
	}
	keys, err := loadKeys(store)
	if err != nil {
		return err
	}
	shown, failed := 0, 0
	for _, p := range packs {
		if !p.matches(filter) {
			continue
		}
		shown++
		candidates := keysFor(keys, p.uuid, p.version, p.identity)
		status := fmt.Sprintf("%s %q: %s", p.id(), p.name, keyStatus(p, candidates))
		if extract {
			target := filepath.Join(outDir, sanitize(p.id()))
			count, err := extractCached(p, candidates, target)
			if err != nil {
				failed++
				status += "; NOT extracted: " + err.Error()
			} else {
				status += fmt.Sprintf("; extracted %d files to %s", count, target)
			}
		}
		fmt.Fprintln(w, status)
	}
	fmt.Fprintf(w, "%d of %d cached packs shown (%s)\n", shown, len(packs), root)
	if extract && shown > 0 && failed == shown {
		return fmt.Errorf("no pack was extracted")
	}
	return nil
}

func keyStatus(p cachedPack, candidates []packKey) string {
	switch {
	case !p.encrypted:
		return "not encrypted"
	case len(candidates) > 0:
		return "encrypted, key stored"
	default:
		return "encrypted, no key stored"
	}
}

func extractCached(p cachedPack, candidates []packKey, target string) (int, error) {
	if p.encrypted && len(candidates) == 0 {
		return 0, fmt.Errorf("no content key stored; join its server again with the payload injected")
	}
	contents, err := readTree(p.dir)
	if err != nil {
		return 0, err
	}
	if p.encrypted {
		if err := decryptWithAny(contents, candidates); err != nil {
			return 0, err
		}
	}
	return writeFiles(contents, target)
}

func decryptWithAny(contents map[string][]byte, candidates []packKey) error {
	var err error
	for _, k := range candidates {
		if err = decryptPack(contents, k.Key); err == nil {
			return nil
		}
	}
	return err
}

func readTree(dir string) (map[string][]byte, error) {
	contents := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		contents[filepath.ToSlash(rel)] = body
		return err
	})
	return contents, err
}
