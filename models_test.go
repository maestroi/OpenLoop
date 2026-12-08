package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeCatalog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "oc.json")
	os.WriteFile(p, []byte(`{"provider":{"prov":{"options":{"apiKey":"SECRETKEY","baseURL":"http://x/v1"},"models":{"big":{"variants":{"medium":{},"xhigh":{}}},"small":{}}}}}`), 0600)
	t.Setenv("OPENCODE_CONFIG", p)
}

func TestModelCatalogAndLadderValidation(t *testing.T) {
	writeCatalog(t)
	got := strings.Join(modelCatalog(), " ")
	if got != "prov/big prov/big#medium prov/big#xhigh prov/small" || strings.Contains(got, "SECRETKEY") {
		t.Fatalf("catalog: %q", got)
	}
	if checkLadder("prov/big#medium,prov/big#xhigh") != nil || checkLadder("") != nil {
		t.Fatal("valid ladders rejected")
	}
	if checkLadder("prov/big#typo") == nil || checkLadder("prov/big#medium,other/x") == nil {
		t.Fatal("unknown models must be rejected")
	}
	c, _ := newTestCtl(t)
	if _, err := c.create("alpha", brief, "", "prov/nope"); err == nil {
		t.Fatal("create must reject an unknown model")
	}
	if _, err := c.create("alpha", brief, "", "prov/small"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.setLadder("alpha", "prov/big#typo"); err == nil {
		t.Fatal("setLadder must reject an unknown model")
	}
	t.Setenv("OPENCODE_CONFIG", "/nonexistent")
	if checkLadder("anything/goes") != nil {
		t.Fatal("without a catalog only syntax is checked")
	}
}

func TestAssetsUpload(t *testing.T) {
	c, _ := newTestCtl(t)
	if _, err := c.create("alpha", brief, "", ""); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(c.Root, "alpha")
	res, err := c.saveAsset("alpha", "tobu.gb", strings.NewReader("ROMDATA"))
	if err != nil || !strings.Contains(res["message"].(string), "roms/tobu.gb") {
		t.Fatalf("upload: %v %v", res, err)
	}
	if b, _ := os.ReadFile(repo + "/roms/tobu.gb"); string(b) != "ROMDATA" {
		t.Fatal("content wrong")
	}
	exec.Command("git", "-C", repo, "add", "-A").Run()
	if out, _ := exec.Command("git", "-C", repo, "status", "--short").Output(); strings.Contains(string(out), "roms") {
		t.Fatalf("a ROM would be committed: %s", out)
	}
	for _, bad := range []string{"../x.gb", "a/b.gb", "x.sh", "x.gb.sh", ".gb", "", strings.Repeat("a", 90) + ".gb"} {
		if _, err := c.saveAsset("alpha", bad, strings.NewReader("x")); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
	if _, err := c.saveAsset("alpha", "empty.gb", strings.NewReader("")); err == nil {
		t.Error("empty file must be rejected")
	}
	if _, err := c.saveAsset("alpha", "big.gb", strings.NewReader(strings.Repeat("x", maxAsset+10))); err == nil {
		t.Error("oversized file must be rejected")
	}
	if ents, _ := os.ReadDir(repo + "/roms"); len(ents) != 1 {
		t.Errorf("temp files left behind: %v", ents)
	}
	os.Symlink("/etc/passwd", repo+"/roms/link.gb")
	if _, err := c.saveAsset("alpha", "link.gb", strings.NewReader("x")); err == nil {
		t.Error("must not write through a symlink")
	}
	os.RemoveAll(repo + "/roms")
	outside := t.TempDir()
	os.Symlink(outside, repo+"/roms") // roms/ redirected elsewhere
	if _, err := c.saveAsset("alpha", "z.gb", strings.NewReader("x")); err == nil {
		t.Error("must refuse a symlinked roms/")
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Errorf("wrote outside the project: %v", ents)
	}
	if _, err := c.saveAsset("../x", "a.gb", strings.NewReader("x")); err == nil {
		t.Error("bad project name must be rejected")
	}
}

func TestProjectsPageGuideModelsAndUploadAPI(t *testing.T) {
	writeCatalog(t)
	c, _ := newTestCtl(t)
	if _, err := c.create("remoteone", brief, "git@github.com:maestroi/QwenBoy.git", "prov/small"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.create("localone", brief, "", ""); err != nil {
		t.Fatal(err)
	}
	h := newHandler(webCfg{Projects: func() []project { return loadProjects(c.projDir()) }, Token: "viewtoken", AdminToken: "admintoken-0123456789", Ctl: c})
	do := func(method, path, tok string, body []byte, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.Host = "vm.lan"
		r.Header.Set("Authorization", "Bearer "+tok)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	page := do("GET", "/projects", "admintoken-0123456789", nil, nil).Body.String()
	for _, want := range []string{"https://github.com/maestroi/QwenBoy/settings/keys/new", "Allow write access", "ssh-ed25519", `"prov/big#xhigh"`, "Models, ROMs and other files", "Add the evidence rule"} {
		if !strings.Contains(page, want) {
			t.Errorf("projects page lacks %q", want)
		}
	}
	viewer := do("GET", "/projects", "viewtoken", nil, nil).Body.String()
	if strings.Contains(viewer, "ssh-ed25519") && strings.Contains(viewer, "Allow write access") && strings.Contains(viewer, "New project") {
		t.Error("viewer must not get the admin forms")
	}
	if w := do("GET", "/api/models", "viewtoken", nil, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "prov/small") || strings.Contains(w.Body.String(), "SECRETKEY") {
		t.Fatalf("/api/models: %d %s", w.Code, w.Body.String())
	}
	up := func(tok, file string, hdr map[string]string) *httptest.ResponseRecorder {
		return do("POST", "/api/projects/localone/assets?file="+file, tok, []byte("ROM"), hdr)
	}
	ok := map[string]string{"X-OpenLoop": "1", "Origin": "http://vm.lan"}
	if w := up("viewtoken", "a.gb", ok); w.Code != 403 {
		t.Errorf("viewer upload: %d", w.Code)
	}
	if w := up("admintoken-0123456789", "a.gb", map[string]string{"Origin": "http://evil.example"}); w.Code != 403 {
		t.Errorf("cross-origin upload: %d", w.Code)
	}
	if w := up("admintoken-0123456789", "a.gb", ok); w.Code != http.StatusOK {
		t.Errorf("admin upload: %d %s", w.Code, w.Body.String())
	}
	if w := up("admintoken-0123456789", "evil.sh", ok); w.Code != 400 {
		t.Errorf("bad name: %d", w.Code)
	}
	body := []byte(`{"name":"ev","brief":"Build a Game Boy emulator in Rust that boots a test ROM.","evidence":true}`)
	if w := do("POST", "/api/projects", "admintoken-0123456789", body, ok); w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	if g, _ := os.ReadFile(filepath.Join(c.Root, "ev", "GOAL.md")); !strings.Contains(string(g), "Evidence rule") || !strings.Contains(string(g), "Game Boy emulator") {
		t.Fatalf("evidence rule not appended: %s", g)
	}
}
