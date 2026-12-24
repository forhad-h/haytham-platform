package policy

import (
	"testing"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

func scn(images ...string) scenario.Scenario {
	sc := scenario.Scenario{}
	for i, img := range images {
		sc.Hosts = append(sc.Hosts, scenario.Host{Name: "h" + string(rune('1'+i)), Image: img})
	}
	return sc
}

func TestImagePinning(t *testing.T) {
	cases := map[string]bool{
		"nginx":                       false, // no tag → latest
		"nginx:latest":                false,
		"nginx:1.27":                  true,
		"ghcr.io/forhad-h/app:v1.2.3": true,
		"localhost:5000/app":          false, // registry port, no tag
		"localhost:5000/app:dev":      true,
		"repo@sha256:" + hex64:        true,
	}
	for img, wantPinned := range cases {
		if got := pinned(img); got != wantPinned {
			t.Errorf("pinned(%q) = %v, want %v", img, got, wantPinned)
		}
	}
}

const hex64 = "0000000000000000000000000000000000000000000000000000000000000000"

func TestUnpinnedWarns(t *testing.T) {
	f := ImagePolicy{}.Evaluate(scn("nginx", "nginx:1.27"))
	if len(f) != 1 || f[0].Rule != "image-pinned" || f[0].Severity != Warn {
		t.Fatalf("expected one pinning warning, got %+v", f)
	}
	if Denied(f) {
		t.Fatal("a warning must not deny the run")
	}
}

func TestAllowListDenies(t *testing.T) {
	p := ImagePolicy{Allow: []string{"ghcr.io/forhad-h/", "docker.io/library/"}}
	f := p.Evaluate(scn("ghcr.io/forhad-h/web:v1", "nginx:1.27", "evil.example.com/x:1"))
	if !Denied(f) {
		t.Fatal("expected a deny finding")
	}
	var denied []string
	for _, x := range f {
		if x.Severity == Deny {
			denied = append(denied, x.Image)
		}
	}
	if len(denied) != 1 || denied[0] != "evil.example.com/x:1" {
		t.Fatalf("wrong images denied: %v", denied)
	}
	// "nginx:1.27" normalizes to docker.io/library/nginx and is allowed; ghcr image is allowed.
}

func TestEmptyAllowAllows(t *testing.T) {
	f := ImagePolicy{}.Evaluate(scn("evil.example.com/x:1"))
	if Denied(f) {
		t.Fatalf("empty allow-list must not deny: %+v", f)
	}
}
