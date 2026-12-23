package api

import "github.com/forhad-h/haytham-platform/internal/atomics"

// AtomicService bundles the atomics catalogue and runner for the API.
type AtomicService struct {
	Catalogue *atomics.Catalogue
	AtomicRunner
}
