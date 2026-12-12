package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

func opencodeConfigPath() string {
	if p := os.Getenv("OPENCODE_CONFIG"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "opencode", "opencode.json")
}

// modelCatalog lists every model id the opencode config offers as provider/model and provider/model#variant,
// so the UI can offer a pick list instead of free text. Only names are read: never keys or URLs.
func modelCatalog() []string {
	data, err := os.ReadFile(opencodeConfigPath())
	if err != nil {
		return nil
	}
	var c struct {
		Provider map[string]struct {
			Models map[string]struct {
				Variants map[string]json.RawMessage `json:"variants"`
			} `json:"models"`
		} `json:"provider"`
	}
	if json.Unmarshal(data, &c) != nil {
		return nil
	}
	var ids []string
	for p, pv := range c.Provider {
		for m, mv := range pv.Models {
			ids = append(ids, p+"/"+m)
			for v := range mv.Variants {
				ids = append(ids, p+"/"+m+"#"+v)
			}
		}
	}
	sort.Strings(ids)
	return ids
}

// checkLadder rejects rungs that are not in the catalog. With no catalog (no config readable) only the syntax is checked.
func checkLadder(ladder string) error {
	if ladder == "" {
		return nil
	}
	cat := modelCatalog()
	if len(cat) == 0 {
		return nil
	}
	known := map[string]bool{}
	for _, id := range cat {
		known[id] = true
	}
	for _, r := range strings.Split(ladder, ",") {
		if !known[r] {
			return apiErr{400, fmt.Sprintf("unknown model %q: pick one the opencode config offers", r)}
		}
	}
	return nil
}

// ---- assets: ROMs and other inputs that must not be in git, uploaded into <repo>/roms/ ----

const maxAsset = 16 << 20

var assetRe = regexp.MustCompile(`(?i)^[a-z0-9][a-z0-9._-]{0,79}\.(gb|gbc|nes|sms|gg|md|sfc|rom|bin|ch8|zip|gz|json|csv|txt|png|wav)$`)

// excludeLocal hides a pattern via .git/info/exclude, so uploaded files are never committed by the loop.
func excludeLocal(repo, pattern string) {
	out, err := exec.Command("git", "-C", repo, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude").Output()
	if err != nil {
		return
	}
	p := strings.TrimSpace(string(out))
	if data, _ := os.ReadFile(p); strings.Contains(string(data), pattern) {
		return
	}
	os.MkdirAll(filepath.Dir(p), 0755)
	if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644); err == nil {
		fmt.Fprintln(f, pattern)
		f.Close()
	}
}

func listAssets(repo string) []string {
	ents, _ := os.ReadDir(filepath.Join(repo, "roms"))
	var out []string
	for _, e := range ents {
		if e.Type().IsRegular() {
			out = append(out, e.Name())
		}
	}
	return out
}

func (c *controller) saveAsset(name, file string, body io.Reader) (map[string]any, error) {
	env, err := c.readEnv(name)
	if err != nil {
		return nil, err
	}
	repo := env["REPO"]
	if !repoReady(repo) {
		return nil, apiErr{409, "connect the project first"}
	}
	if !assetRe.MatchString(file) {
		return nil, apiErr{400, "file name must be letters, digits, . _ - with a ROM or data extension (gb gbc nes sms gg md sfc rom bin ch8 zip gz json csv txt png wav)"}
	}
	dir := filepath.Join(repo, "roms")
	if fi, err := os.Lstat(dir); err == nil && !fi.IsDir() { // a symlink (or file) named roms/ in the repo must not redirect the write
		return nil, apiErr{409, "roms/ in this repo is not a plain directory"}
	}
	os.MkdirAll(dir, 0755)
	excludeLocal(repo, "roms/")
	dst := filepath.Join(dir, file)
	if fi, err := os.Lstat(dst); err == nil && !fi.Mode().IsRegular() {
		return nil, apiErr{409, "refusing to overwrite a non-regular file"}
	}
	f, err := os.CreateTemp(dir, ".upload-*") // O_EXCL with a random name: never follows a planted link
	if err != nil {
		return nil, apiErr{500, err.Error()}
	}
	tmp := f.Name()
	n, err := io.Copy(f, io.LimitReader(body, maxAsset+1))
	f.Close()
	if err != nil || n > maxAsset || n == 0 {
		os.Remove(tmp)
		return nil, apiErr{400, fmt.Sprintf("file must be 1 byte to %d MB", maxAsset>>20)}
	}
	os.Chmod(tmp, 0644)
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return nil, apiErr{500, err.Error()}
	}
	return map[string]any{"name": name, "message": fmt.Sprintf("Uploaded roms/%s (%d bytes). It is not committed to git.", file, n)}, nil
}

func modelsHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(modelCatalog())
}
