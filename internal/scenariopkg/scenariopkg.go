// Package scenariopkg stores scenarios as OCI artifacts, so any OCI registry (Harbor, GHCR, ECR, a
// local registry:2) can hold and version them.
//
// An artifact is an OCI image manifest (version 1.1) with artifactType ArtifactType. Its config blob is
// the scenario document as JSON, so a registry or `oras manifest fetch-config` shows what it is without
// unpacking. Its single layer is a gzipped tar of the scenario directory: scenario.yaml plus any files
// next to it (assets, notes). The tar is built deterministically, so pushing the same directory twice
// gives the same digest.
package scenariopkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2"
	"oras.land/oras-go/v2/content"
	"oras.land/oras-go/v2/content/memory"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// Media types of a packaged scenario.
const (
	ArtifactType     = "application/vnd.haytham.scenario.v1"
	ConfigMediaType  = "application/vnd.haytham.scenario.config.v1+json"
	ContentMediaType = "application/vnd.haytham.scenario.content.v1.tar+gzip"

	// AnnotationSlug carries the scenario's slug on the manifest.
	AnnotationSlug = "dev.haytham.scenario.slug"
)

// Limits that keep a hostile artifact from filling the disk or memory on pull.
const (
	MaxFiles     = 1000
	MaxFileBytes = 64 << 20
	MaxTotal     = 256 << 20
	maxConfig    = 4 << 20
)

// Package is a scenario directory read into memory and ready to push.
type Package struct {
	Scenario scenario.Scenario
	config   []byte
	content  []byte
}

// Load reads and validates the scenario in dir and packs it. Only regular files are packed; symlinks
// and other special files are rejected so the artifact means the same thing on every machine.
func Load(dir string) (*Package, error) {
	data, err := os.ReadFile(filepath.Join(dir, "scenario.yaml"))
	if err != nil {
		return nil, err
	}
	sc, err := scenario.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", dir, err)
	}
	if base := filepath.Base(filepath.Clean(dir)); base != sc.Slug {
		return nil, fmt.Errorf("%s: slug %q must match its directory %q", dir, sc.Slug, base)
	}
	tgz, err := packDir(dir)
	if err != nil {
		return nil, err
	}
	cfg, err := json.Marshal(sc)
	if err != nil {
		return nil, err
	}
	return &Package{Scenario: sc, config: cfg, content: tgz}, nil
}

func packDir(dir string) ([]byte, error) {
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: only regular files can be packed", p)
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(files) > MaxFiles {
		return nil, fmt.Errorf("%s: %d files, more than %d", dir, len(files), MaxFiles)
	}
	slices.Sort(files)

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	var total int64
	for _, p := range files {
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		if len(data) > MaxFileBytes {
			return nil, fmt.Errorf("%s: larger than %d bytes", p, MaxFileBytes)
		}
		total += int64(len(data))
		if total > MaxTotal {
			return nil, fmt.Errorf("%s: more than %d bytes in all", dir, MaxTotal)
		}
		hdr := &tar.Header{
			Name:     filepath.ToSlash(rel),
			Mode:     0o644,
			Size:     int64(len(data)),
			Typeflag: tar.TypeReg,
			Format:   tar.FormatPAX,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return nil, err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Push stores the package in target under tag and returns the manifest descriptor.
func (p *Package) Push(ctx context.Context, target oras.Target, tag string) (ocispec.Descriptor, error) {
	mem := memory.New()
	cfg := content.NewDescriptorFromBytes(ConfigMediaType, p.config)
	layer := content.NewDescriptorFromBytes(ContentMediaType, p.content)
	layer.Annotations = map[string]string{ocispec.AnnotationTitle: p.Scenario.Slug + ".tar.gz"}
	for _, b := range []struct {
		d    ocispec.Descriptor
		data []byte
	}{{cfg, p.config}, {layer, p.content}} {
		if err := mem.Push(ctx, b.d, bytes.NewReader(b.data)); err != nil {
			return ocispec.Descriptor{}, err
		}
	}
	manifest, err := oras.PackManifest(ctx, mem, oras.PackManifestVersion1_1, ArtifactType, oras.PackManifestOptions{
		ConfigDescriptor: &cfg,
		Layers:           []ocispec.Descriptor{layer},
		ManifestAnnotations: map[string]string{
			ocispec.AnnotationTitle: p.Scenario.Name,
			AnnotationSlug:          p.Scenario.Slug,
			// A fixed created time keeps the manifest digest a function of the content alone.
			ocispec.AnnotationCreated: "1970-01-01T00:00:00Z",
		},
	})
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	if err := mem.Tag(ctx, manifest, tag); err != nil {
		return ocispec.Descriptor{}, err
	}
	return oras.Copy(ctx, mem, tag, target, tag, oras.DefaultCopyOptions)
}

// Pulled is a scenario fetched from a registry.
type Pulled struct {
	Scenario scenario.Scenario
	Digest   digest.Digest
	Dir      string
}

// PullOptions control where a pulled scenario is written.
type PullOptions struct {
	// Dir is the scenarios directory; the scenario lands in Dir/<slug>.
	Dir string
	// Force replaces an existing Dir/<slug>.
	Force bool
}

// Pull fetches the scenario tagged ref from src, checks it, and writes it to opts.Dir/<slug>. Nothing
// is written unless the artifact is a valid scenario.
func Pull(ctx context.Context, src oras.ReadOnlyTarget, ref string, opts PullOptions) (*Pulled, error) {
	desc, err := src.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	if desc.MediaType != ocispec.MediaTypeImageManifest {
		return nil, fmt.Errorf("%s: media type %q is not an OCI image manifest", ref, desc.MediaType)
	}
	mb, err := content.FetchAll(ctx, src, desc)
	if err != nil {
		return nil, err
	}
	var m ocispec.Manifest
	if err := json.Unmarshal(mb, &m); err != nil {
		return nil, fmt.Errorf("%s: manifest: %w", ref, err)
	}
	if m.ArtifactType != ArtifactType {
		return nil, fmt.Errorf("%s: artifact type %q is not a Haytham scenario (%s)", ref, m.ArtifactType, ArtifactType)
	}
	if m.Config.MediaType != ConfigMediaType || m.Config.Size > maxConfig {
		return nil, fmt.Errorf("%s: unexpected config %q of %d bytes", ref, m.Config.MediaType, m.Config.Size)
	}
	if len(m.Layers) != 1 || m.Layers[0].MediaType != ContentMediaType || m.Layers[0].Size > MaxTotal {
		return nil, fmt.Errorf("%s: want one %s layer", ref, ContentMediaType)
	}
	// FetchAll checks the layer's size and digest before anything is unpacked.
	layer, err := content.FetchAll(ctx, src, m.Layers[0])
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(opts.Dir, 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(opts.Dir, ".pull-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if err := unpack(bytes.NewReader(layer), tmp); err != nil {
		return nil, fmt.Errorf("%s: %w", ref, err)
	}
	data, err := os.ReadFile(filepath.Join(tmp, "scenario.yaml"))
	if err != nil {
		return nil, fmt.Errorf("%s: artifact has no scenario.yaml", ref)
	}
	sc, err := scenario.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", ref, err)
	}
	dest := filepath.Join(opts.Dir, sc.Slug)
	if _, err := os.Lstat(dest); err == nil {
		if !opts.Force {
			return nil, fmt.Errorf("%s already exists (use --force to replace it)", dest)
		}
		if err := os.RemoveAll(dest); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return nil, err
	}
	if err := os.Chmod(dest, 0o755); err != nil {
		return nil, err
	}
	return &Pulled{Scenario: sc, Digest: desc.Digest, Dir: dest}, nil
}

// unpack extracts a scenario tarball into dir. Only regular files with clean relative paths are
// accepted, within the package limits.
func unpack(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	var files int
	var total int64
	seen := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("entry %q: only regular files are allowed", hdr.Name)
		}
		name := hdr.Name
		if name == "" || path.IsAbs(name) || strings.Contains(name, `\`) || path.Clean(name) != name ||
			name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("entry %q: unsafe path", hdr.Name)
		}
		if seen[name] {
			return fmt.Errorf("entry %q: duplicate", name)
		}
		seen[name] = true
		files++
		total += hdr.Size
		if files > MaxFiles || hdr.Size > MaxFileBytes || total > MaxTotal || hdr.Size < 0 {
			return errors.New("content exceeds the package limits")
		}
		target := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, io.LimitReader(tr, hdr.Size))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
}
