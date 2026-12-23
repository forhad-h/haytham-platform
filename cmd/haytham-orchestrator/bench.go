package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"

	"github.com/forhad-h/haytham-platform/internal/bench"
	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// benchCmd provisions ranges straight through the provisioner (no API, store or Temporal), so the number
// is the cluster's time to ready, and fails if it exceeds --max.
func benchCmd(args []string) error {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	file := fs.String("scenario", "test/bench/scenario.yaml", "scenario file whose hosts are counted")
	hosts := fs.Int("hosts", 50, "number of hosts to bring up")
	maxReady := fs.Duration("max", 10*time.Minute, "fail if all hosts are not ready within this time")
	kubeconfig := fs.String("kubeconfig", "", "path to a kubeconfig (default: $KUBECONFIG, ~/.kube/config, then in-cluster)")
	policyEngine := fs.String("policy-engine", string(rangeprov.PolicyKubernetes), "kubernetes or cilium")
	prepull := fs.Bool("prepull", false, "apply the image pre-pull DaemonSet for the scenario and wait for it before timing")
	keep := fs.Bool("keep", false, "leave the ranges in place afterwards")
	jsonOut := fs.String("json", "", "also write the result as JSON to this file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	sc, err := scenario.Parse(data)
	if err != nil {
		return fmt.Errorf("%s: %w", *file, err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg, err := kubeConfig(*kubeconfig)
	if err != nil {
		return err
	}
	kube, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return err
	}
	prov := rangeprov.New(kube, log)
	prov.PollInterval = time.Second
	if rangeprov.PolicyEngine(*policyEngine) == rangeprov.PolicyCilium {
		prov.Policies = rangeprov.PolicyCilium
		if prov.Dynamic, err = dynamic.NewForConfig(cfg); err != nil {
			return err
		}
	}

	if *prepull {
		start := time.Now()
		if err := prov.EnsurePrepull(ctx, rangeprov.CatalogImages([]scenario.Scenario{sc}), rangeprov.DefaultPrepullBusybox, rangeprov.DefaultPrepullPause); err != nil {
			return err
		}
		err := wait.PollUntilContextTimeout(ctx, 2*time.Second, 10*time.Minute, true, prov.PrepullReady)
		if err != nil {
			return fmt.Errorf("image pre-pull did not finish: %w", err)
		}
		fmt.Printf("images pre-pulled on every node in %s\n", time.Since(start).Round(time.Second))
	}

	fmt.Printf("bringing up %d hosts of %s ...\n", *hosts, sc.Slug)
	res, err := bench.Run(ctx, prov, sc, bench.Options{Hosts: *hosts, Timeout: *maxReady, Keep: *keep})
	if err != nil {
		return err
	}
	if err := res.WriteTable(os.Stdout); err != nil {
		return err
	}
	if *jsonOut != "" {
		b, _ := json.MarshalIndent(res, "", "  ")
		if err := os.WriteFile(*jsonOut, b, 0o644); err != nil {
			return err
		}
	}
	if !res.OK() {
		return errors.New("not every host became ready within --max")
	}
	return nil
}
