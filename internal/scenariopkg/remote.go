package scenariopkg

import (
	"fmt"

	"oras.land/oras-go/v2/registry"
	"oras.land/oras-go/v2/registry/remote"
	"oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/credentials"
	"oras.land/oras-go/v2/registry/remote/retry"
)

// RemoteOptions configure access to a registry.
type RemoteOptions struct {
	// PlainHTTP talks to the registry over http (a local registry:2 for development).
	PlainHTTP bool
	// NoDockerCredentials skips the docker credential store (~/.docker/config.json and its helpers).
	NoDockerCredentials bool
}

// Remote opens the repository named by ref ("registry/repo:tag" or "registry/repo@sha256:..."; the tag
// defaults to latest) and returns it with the tag or digest to use. Credentials come from the docker
// credential store, the same one `docker login` and `oras login` write.
func Remote(ref string, opts RemoteOptions) (*remote.Repository, string, error) {
	r, err := registry.ParseReference(ref)
	if err != nil {
		return nil, "", fmt.Errorf("reference %q: %w", ref, err)
	}
	if r.Reference == "" {
		r.Reference = "latest"
	}
	repo, err := remote.NewRepository(r.Registry + "/" + r.Repository)
	if err != nil {
		return nil, "", err
	}
	repo.PlainHTTP = opts.PlainHTTP
	client := &auth.Client{Client: retry.DefaultClient, Cache: auth.NewCache()}
	client.SetUserAgent("haytham")
	if !opts.NoDockerCredentials {
		store, err := credentials.NewStoreFromDocker(credentials.StoreOptions{})
		if err != nil {
			return nil, "", fmt.Errorf("docker credentials: %w", err)
		}
		client.Credential = credentials.Credential(store)
	}
	repo.Client = client
	return repo, r.Reference, nil
}
