// Command haytham is the Ibn al-Haytham command line: author, check and share range scenarios.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/scenariopkg"
	"github.com/forhad-h/haytham-platform/internal/version"
)

const usage = `usage: haytham <command>

commands:
  scenario validate <dir|scenario.yaml>...   check scenarios against format v1
  scenario push [--plain-http] <dir> <ref>   store a scenario directory as an OCI artifact
  scenario pull [--plain-http] [--dir scenarios] [--force] <ref>
                                             fetch a scenario into <dir>/<slug>
  scenario hash-flag [flag]                  print a flag's sha256 for scenario.yaml (reads stdin if no argument)
  scenario schema                            print the format v1 JSON Schema
  version                                    print the version

<ref> is registry/repository[:tag|@digest]; the tag defaults to latest. Registry
credentials come from the docker credential store (docker login or oras login).`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdin, os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// errUsage reports a malformed command line with the full help text.
var errUsage = fmt.Errorf("%s", strings.TrimSpace(usage))

func run(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "version":
		_, err := fmt.Fprintln(stdout, version.String())
		return err
	case "scenario":
		if len(args) < 2 {
			return errUsage
		}
		return scenarioCmd(ctx, args[1], args[2:], stdin, stdout)
	case "help", "-h", "--help":
		_, err := fmt.Fprintln(stdout, usage)
		return err
	default:
		return fmt.Errorf("unknown command %q\n%s", args[0], usage)
	}
}

func scenarioCmd(ctx context.Context, cmd string, args []string, stdin io.Reader, stdout io.Writer) error {
	switch cmd {
	case "validate":
		return validate(args, stdout)
	case "push":
		fs := flag.NewFlagSet("push", flag.ContinueOnError)
		plain := fs.Bool("plain-http", false, "use http, not https (local registry)")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() != 2 {
			return errors.New("usage: haytham scenario push [--plain-http] <dir> <ref>")
		}
		pkg, err := scenariopkg.Load(fs.Arg(0))
		if err != nil {
			return err
		}
		repo, tag, err := scenariopkg.Remote(fs.Arg(1), scenariopkg.RemoteOptions{PlainHTTP: *plain})
		if err != nil {
			return err
		}
		desc, err := pkg.Push(ctx, repo, tag)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "pushed %s to %s/%s:%s\ndigest: %s\n", pkg.Scenario.Slug, repo.Reference.Registry, repo.Reference.Repository, tag, desc.Digest)
		return err
	case "pull":
		fs := flag.NewFlagSet("pull", flag.ContinueOnError)
		plain := fs.Bool("plain-http", false, "use http, not https (local registry)")
		dir := fs.String("dir", "scenarios", "scenarios directory; the scenario lands in <dir>/<slug>")
		force := fs.Bool("force", false, "replace an existing <dir>/<slug>")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: haytham scenario pull [--plain-http] [--dir scenarios] [--force] <ref>")
		}
		repo, ref, err := scenariopkg.Remote(fs.Arg(0), scenariopkg.RemoteOptions{PlainHTTP: *plain})
		if err != nil {
			return err
		}
		p, err := scenariopkg.Pull(ctx, repo, ref, scenariopkg.PullOptions{Dir: *dir, Force: *force})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "pulled %s into %s\ndigest: %s\n", p.Scenario.Slug, p.Dir, p.Digest)
		return err
	case "hash-flag":
		var text string
		switch len(args) {
		case 0:
			line, err := bufio.NewReader(stdin).ReadString('\n')
			if err != nil && !errors.Is(err, io.EOF) {
				return err
			}
			text = strings.TrimRight(line, "\r\n")
		case 1:
			text = args[0]
		default:
			return errors.New("usage: haytham scenario hash-flag [flag]")
		}
		if text == "" {
			return errors.New("empty flag")
		}
		sum := sha256.Sum256([]byte(text))
		_, err := fmt.Fprintln(stdout, hex.EncodeToString(sum[:]))
		return err
	case "schema":
		_, err := stdout.Write(scenario.Schema())
		return err
	default:
		return fmt.Errorf("unknown scenario command %q\n%s", cmd, usage)
	}
}

func validate(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: haytham scenario validate <dir|scenario.yaml> [more]")
	}
	var failed int
	for _, a := range args {
		p := a
		if st, err := os.Stat(a); err == nil && st.IsDir() {
			p = filepath.Join(a, "scenario.yaml")
		}
		data, err := os.ReadFile(p)
		if err == nil {
			_, err = scenario.Parse(data)
		}
		if err != nil {
			failed++
			_, _ = fmt.Fprintf(stdout, "FAIL %s\n%v\n", p, err)
			continue
		}
		_, _ = fmt.Fprintf(stdout, "ok   %s\n", p)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d scenarios failed", failed, len(args))
	}
	return nil
}
