package scenariopkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-containerregistry/pkg/registry"
	"github.com/opencontainers/image-spec/specs-go"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2/content"
	"oras.land/oras-go/v2/content/memory"
)

func copyScenario(t *testing.T, slug string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), slug)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "scenarios", slug, "scenario.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "scenario.yaml"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestPushPullThroughRegistry(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(registry.New())
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	dir := copyScenario(t, "dvwa")
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "hint.md"), []byte("look at the users table\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pkg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	ref := host + "/scenarios/dvwa:1.0.0"
	repo, tag, err := Remote(ref, RemoteOptions{PlainHTTP: true, NoDockerCredentials: true})
	if err != nil {
		t.Fatal(err)
	}
	desc, err := pkg.Push(ctx, repo, tag)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}

	// Same directory, same digest.
	again, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	desc2, err := again.Push(ctx, repo, "again")
	if err != nil {
		t.Fatal(err)
	}
	if desc.Digest != desc2.Digest {
		t.Errorf("push is not reproducible: %s vs %s", desc.Digest, desc2.Digest)
	}

	out := t.TempDir()
	pulled, err := Pull(ctx, repo, tag, PullOptions{Dir: out})
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if pulled.Scenario.Slug != "dvwa" || pulled.Digest != desc.Digest {
		t.Errorf("pulled %+v", pulled)
	}
	hint, err := os.ReadFile(filepath.Join(out, "dvwa", "assets", "hint.md"))
	if err != nil || string(hint) != "look at the users table\n" {
		t.Errorf("asset = %q, %v", hint, err)
	}
	if _, err := Pull(ctx, repo, tag, PullOptions{Dir: out}); err == nil {
		t.Error("second pull overwrote without --force")
	}
	if _, err := Pull(ctx, repo, tag, PullOptions{Dir: out, Force: true}); err != nil {
		t.Errorf("forced pull: %v", err)
	}
	entries, _ := os.ReadDir(out)
	if len(entries) != 1 {
		t.Errorf("leftover temp directories: %v", entries)
	}
}

func TestLoadRejects(t *testing.T) {
	dir := copyScenario(t, "dvwa")
	renamed := filepath.Join(filepath.Dir(dir), "other")
	if err := os.Rename(dir, renamed); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(renamed); err == nil {
		t.Error("accepted a directory whose name is not the slug")
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(renamed, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(renamed, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Error("packed a symlink")
	}
}

// pushRaw tags a hand-built artifact in a memory store.
func pushRaw(t *testing.T, artifactType string, files map[string]string, extra func(*tar.Writer)) (*memory.Store, string) {
	t.Helper()
	ctx := context.Background()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	if extra != nil {
		extra(tw)
	}
	_ = tw.Close()
	_ = gz.Close()

	st := memory.New()
	cfg := content.NewDescriptorFromBytes(ConfigMediaType, []byte("{}"))
	layer := content.NewDescriptorFromBytes(ContentMediaType, buf.Bytes())
	_ = st.Push(ctx, cfg, bytes.NewReader([]byte("{}")))
	_ = st.Push(ctx, layer, bytes.NewReader(buf.Bytes()))
	m := ocispec.Manifest{
		Versioned:    specsVersioned(),
		MediaType:    ocispec.MediaTypeImageManifest,
		ArtifactType: artifactType,
		Config:       cfg,
		Layers:       []ocispec.Descriptor{layer},
	}
	mb, _ := json.Marshal(m)
	md := content.NewDescriptorFromBytes(ocispec.MediaTypeImageManifest, mb)
	if err := st.Push(ctx, md, bytes.NewReader(mb)); err != nil {
		t.Fatal(err)
	}
	if err := st.Tag(ctx, md, "t"); err != nil {
		t.Fatal(err)
	}
	return st, "t"
}

func TestPullRejectsHostileArtifacts(t *testing.T) {
	ctx := context.Background()
	good, err := os.ReadFile("../../scenarios/dvwa/scenario.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		artifactType string
		files        map[string]string
		extra        func(*tar.Writer)
	}{
		"wrong artifact type": {"application/vnd.other", map[string]string{"scenario.yaml": string(good)}, nil},
		"path traversal":      {ArtifactType, map[string]string{"scenario.yaml": string(good), "../escape": "x"}, nil},
		"absolute path":       {ArtifactType, map[string]string{"scenario.yaml": string(good), "/tmp/escape": "x"}, nil},
		"no scenario":         {ArtifactType, map[string]string{"readme.md": "x"}, nil},
		"invalid scenario":    {ArtifactType, map[string]string{"scenario.yaml": "slug: x\n"}, nil},
		"symlink entry": {ArtifactType, map[string]string{"scenario.yaml": string(good)}, func(tw *tar.Writer) {
			_ = tw.WriteHeader(&tar.Header{Name: "link", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink})
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			st, tag := pushRaw(t, c.artifactType, c.files, c.extra)
			out := t.TempDir()
			if _, err := Pull(ctx, st, tag, PullOptions{Dir: out}); err == nil {
				t.Fatal("expected error")
			}
			entries, _ := os.ReadDir(out)
			if len(entries) != 0 {
				t.Errorf("wrote %v", entries)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(out), "escape")); err == nil {
				t.Error("escaped the target directory")
			}
		})
	}
}

func specsVersioned() specs.Versioned { return specs.Versioned{SchemaVersion: 2} }
