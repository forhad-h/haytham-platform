// Package policy enforces range security rules on a scenario before it is turned into Kubernetes objects.
// It is the in-process equivalent of the admission policies (OPA/Gatekeeper) that guard range namespaces
// on a real cluster: the scenario format already forbids privileged pods and host mounts by not having
// fields for them, so the rule left to enforce here is the container image allow-list, plus a
// supply-chain hygiene check that images are pinned rather than floating on a mutable tag.
package policy

import (
	"fmt"
	"strings"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// Severity is how strongly a finding is treated.
type Severity string

const (
	// Deny blocks a run from launching.
	Deny Severity = "deny"
	// Warn is reported to authors but does not block.
	Warn Severity = "warn"
)

// Finding is one image-policy result against a scenario host.
type Finding struct {
	Host     string   `json:"host"`
	Image    string   `json:"image"`
	Rule     string   `json:"rule"`
	Message  string   `json:"message"`
	Severity Severity `json:"severity"`
}

// ImagePolicy is the image allow-list for a deployment. An empty Allow list means every registry is
// allowed (the default, so the shipped catalogue keeps working); set it to lock a range down to trusted
// registries.
type ImagePolicy struct {
	// Allow is a list of registry/repository prefixes. An image is permitted if it has one of them as a
	// prefix, for example "ghcr.io/forhad-h/" or "docker.io/library/".
	Allow []string
}

// Evaluate returns every policy finding for a scenario's host images. Allow-list violations are Deny;
// unpinned or :latest images are Warn.
func (p ImagePolicy) Evaluate(sc scenario.Scenario) []Finding {
	var out []Finding
	for _, h := range sc.Hosts {
		img := strings.TrimSpace(h.Image)
		if img == "" {
			continue // the scenario validator already rejects an empty image
		}
		if !pinned(img) {
			out = append(out, Finding{
				Host: h.Name, Image: img, Rule: "image-pinned", Severity: Warn,
				Message: "image is not pinned to a specific tag or digest; it may change under the range",
			})
		}
		if len(p.Allow) > 0 && !allowed(img, p.Allow) {
			out = append(out, Finding{
				Host: h.Name, Image: img, Rule: "image-allow-list", Severity: Deny,
				Message: fmt.Sprintf("image registry is not in the allow-list %v", p.Allow),
			})
		}
	}
	return out
}

// Denied reports whether any finding blocks the run.
func Denied(findings []Finding) bool {
	for _, f := range findings {
		if f.Severity == Deny {
			return true
		}
	}
	return false
}

// pinned reports whether an image reference names a specific tag (not "latest") or a digest.
func pinned(image string) bool {
	if strings.Contains(image, "@sha256:") {
		return true
	}
	// A tag is the part after the last colon, but a registry host may carry a port (host:5000/img), so
	// only count a colon that comes after the last slash.
	name := image
	if i := strings.LastIndex(image, "/"); i >= 0 {
		name = image[i+1:]
	}
	_, _, ok := strings.Cut(name, ":")
	if !ok {
		return false // no tag at all → floats on :latest
	}
	return !strings.HasSuffix(name, ":latest")
}

// allowed reports whether an image matches one of the allow-list prefixes. Matching is done on the
// normalized reference so that "nginx" and "docker.io/library/nginx" compare equal.
func allowed(image string, allow []string) bool {
	norm := normalize(image)
	for _, a := range allow {
		if strings.HasPrefix(norm, normalize(a)) {
			return true
		}
	}
	return false
}

// normalize expands a Docker-style short image reference to its canonical registry/repository form so an
// allow-list prefix matches regardless of how the author wrote the image.
func normalize(ref string) string {
	ref = strings.TrimSpace(ref)
	// With no slash the whole ref is a Docker Hub library image (any ":" is a tag, not a registry port).
	i := strings.Index(ref, "/")
	if i < 0 {
		return "docker.io/library/" + ref
	}
	// A leading segment with a dot or colon, or "localhost", is a registry host; otherwise it is Docker Hub.
	first := ref[:i]
	if strings.ContainsAny(first, ".:") || first == "localhost" {
		return ref
	}
	return "docker.io/" + ref
}
