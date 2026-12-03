// Command envctl is a small CLI for requesting and managing DevEnvironments.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"
	"text/tabwriter"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/apimachinery/pkg/util/wait"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	platformv1 "github.com/udaymanaguli/k8s-dev-environment-controller/api/v1alpha1"
	"github.com/udaymanaguli/k8s-dev-environment-controller/internal/controller"
)

var version = "dev"

const usageText = `envctl - self-service Kubernetes dev environments

Usage:
  envctl create --name NAME [--owner USER] [--size small|medium] [--ttl 24h] [--repo URL --path PATH --revision REV]
  envctl list
  envctl delete --name NAME
  envctl version

Uses your current kubeconfig context.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usageText)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]

	switch cmd {
	case "help", "-h", "--help":
		fmt.Print(usageText)
		return
	case "version":
		fmt.Println(version)
		return
	}

	c, err := newClient()
	if err != nil {
		fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	switch cmd {
	case "create":
		err = runCreate(ctx, c, args)
	case "list":
		err = runList(ctx, c)
	case "delete":
		err = runDelete(ctx, c, args)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usageText)
		os.Exit(2)
	}
	if err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func newClient() (client.Client, error) {
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		return nil, err
	}
	if err := platformv1.AddToScheme(scheme); err != nil {
		return nil, err
	}
	cfg, err := ctrl.GetConfig()
	if err != nil {
		return nil, fmt.Errorf("loading kubeconfig: %w", err)
	}
	return client.New(cfg, client.Options{Scheme: scheme})
}

func runCreate(ctx context.Context, c client.Client, args []string) error {
	fs := flag.NewFlagSet("create", flag.ExitOnError)
	name := fs.String("name", "", "environment name (required, DNS label)")
	owner := fs.String("owner", defaultOwner(), "user who becomes admin of the environment")
	size := fs.String("size", "small", "small or medium")
	ttl := fs.Duration("ttl", 24*time.Hour, "how long the environment lives")
	repo := fs.String("repo", "", "optional Git repo for Argo CD to deploy")
	path := fs.String("path", "", "path inside the repo")
	revision := fs.String("revision", "", "branch, tag or commit")
	timeout := fs.Duration("timeout", 2*time.Minute, "how long to wait for the environment to become ready")
	_ = fs.Parse(args)

	if *name == "" {
		return fmt.Errorf("--name is required")
	}
	if errs := validation.IsDNS1123Label(controller.NamespaceName(*name)); len(errs) > 0 {
		return fmt.Errorf("invalid name %q: %s", *name, errs[0])
	}
	if *owner == "" {
		return fmt.Errorf("--owner is required (could not infer one from $USER)")
	}
	if err := controller.ValidateTTL(*ttl); err != nil {
		return err
	}
	if _, err := controller.SizeFor(*size); err != nil {
		return err
	}

	env := &platformv1.DevEnvironment{
		ObjectMeta: metav1.ObjectMeta{Name: *name},
		Spec: platformv1.DevEnvironmentSpec{
			Owner: *owner,
			Size:  *size,
			TTL:   metav1.Duration{Duration: *ttl},
		},
	}
	if *repo != "" {
		env.Spec.Repo = &platformv1.RepoSpec{URL: *repo, Path: *path, Revision: *revision}
	}

	if err := c.Create(ctx, env); err != nil {
		if apierrors.IsAlreadyExists(err) {
			return fmt.Errorf("environment %q already exists", *name)
		}
		return err
	}
	fmt.Printf("Creating environment %q...\n", *name)

	key := client.ObjectKeyFromObject(env)
	err := wait.PollUntilContextTimeout(ctx, time.Second, *timeout, true, func(ctx context.Context) (bool, error) {
		if err := c.Get(ctx, key, env); err != nil {
			return false, err
		}
		switch env.Status.Phase {
		case platformv1.PhaseReady:
			return true, nil
		case platformv1.PhaseFailed:
			return false, fmt.Errorf("environment failed: %s", readyMessage(env))
		}
		return false, nil
	})
	if err != nil {
		return err
	}

	fmt.Printf("\nEnvironment %q is ready\n", env.Name)
	fmt.Printf("  namespace: %s\n", env.Status.Namespace)
	fmt.Printf("  owner:     %s\n", env.Spec.Owner)
	if env.Status.ExpiresAt != nil {
		fmt.Printf("  expires:   %s (in %s)\n", env.Status.ExpiresAt.Format(time.RFC3339),
			time.Until(env.Status.ExpiresAt.Time).Round(time.Second))
	}
	fmt.Printf("\nTry: kubectl -n %s get all\n", env.Status.Namespace)
	return nil
}

func runList(ctx context.Context, c client.Client) error {
	var list platformv1.DevEnvironmentList
	if err := c.List(ctx, &list); err != nil {
		return err
	}
	sort.Slice(list.Items, func(i, j int) bool { return list.Items[i].Name < list.Items[j].Name })

	w := tabwriter.NewWriter(os.Stdout, 0, 8, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tOWNER\tSIZE\tPHASE\tNAMESPACE\tEXPIRES IN")
	for _, e := range list.Items {
		phase := e.Status.Phase
		if !e.DeletionTimestamp.IsZero() {
			phase = "Terminating"
		}
		left := "-"
		if e.Status.ExpiresAt != nil {
			left = time.Until(e.Status.ExpiresAt.Time).Round(time.Minute).String()
		}
		size := e.Spec.Size
		if size == "" {
			size = "small"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", e.Name, e.Spec.Owner, size, phase, e.Status.Namespace, left)
	}
	return w.Flush()
}

func runDelete(ctx context.Context, c client.Client, args []string) error {
	fs := flag.NewFlagSet("delete", flag.ExitOnError)
	name := fs.String("name", "", "environment name (required)")
	_ = fs.Parse(args)
	if *name == "" {
		return fmt.Errorf("--name is required")
	}
	env := &platformv1.DevEnvironment{ObjectMeta: metav1.ObjectMeta{Name: *name}}
	if err := c.Delete(ctx, env); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("environment %q not found", *name)
		}
		return err
	}
	fmt.Printf("Deleting environment %q (the controller removes its namespace)\n", *name)
	return nil
}

func readyMessage(env *platformv1.DevEnvironment) string {
	for _, cond := range env.Status.Conditions {
		if cond.Type == "Ready" {
			return cond.Message
		}
	}
	return "unknown"
}

func defaultOwner() string {
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	return os.Getenv("USERNAME")
}
