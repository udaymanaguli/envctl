package controller

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	platformv1 "github.com/udaymanaguli/k8s-dev-environment-controller/api/v1alpha1"
)

func newTestReconciler(t *testing.T, objs ...client.Object) (*DevEnvironmentReconciler, client.Client) {
	t.Helper()
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	if err := platformv1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().
		WithScheme(s).
		WithObjects(objs...).
		WithStatusSubresource(&platformv1.DevEnvironment{}).
		Build()
	return &DevEnvironmentReconciler{Client: c, Scheme: s, ArgoNamespace: "argocd"}, c
}

func newEnv(name string, ttl time.Duration, size string) *platformv1.DevEnvironment {
	return &platformv1.DevEnvironment{
		ObjectMeta: metav1.ObjectMeta{Name: name, CreationTimestamp: metav1.Now()},
		Spec: platformv1.DevEnvironmentSpec{
			Owner: "alice@example.com",
			Size:  size,
			TTL:   metav1.Duration{Duration: ttl},
		},
	}
}

func TestReconcileProvisionsEnvironment(t *testing.T) {
	ctx := context.Background()
	r, c := newTestReconciler(t, newEnv("payments", time.Hour, "medium"))
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: "payments"}}

	res, err := r.Reconcile(ctx, req)
	if err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if res.RequeueAfter <= 0 {
		t.Errorf("expected a requeue before TTL expiry, got %+v", res)
	}

	ns := "env-payments"
	var nsObj corev1.Namespace
	if err := c.Get(ctx, types.NamespacedName{Name: ns}, &nsObj); err != nil {
		t.Fatalf("namespace not created: %v", err)
	}
	if nsObj.Labels[LabelManagedBy] != "envctl" {
		t.Errorf("namespace missing managed-by label: %v", nsObj.Labels)
	}
	if nsObj.Annotations[AnnotationOwner] != "alice@example.com" {
		t.Errorf("namespace missing owner annotation: %v", nsObj.Annotations)
	}

	var rq corev1.ResourceQuota
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: QuotaName}, &rq); err != nil {
		t.Fatalf("quota not created: %v", err)
	}
	cpu := rq.Spec.Hard[corev1.ResourceRequestsCPU]
	if cpu.String() != "4" {
		t.Errorf("medium quota requests.cpu = %s, want 4", cpu.String())
	}

	var rb rbacv1.RoleBinding
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: RoleBindingName}, &rb); err != nil {
		t.Fatalf("rolebinding not created: %v", err)
	}
	if len(rb.Subjects) != 1 || rb.Subjects[0].Name != "alice@example.com" {
		t.Errorf("unexpected rolebinding subjects: %+v", rb.Subjects)
	}

	var np networkingv1.NetworkPolicy
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: "default-deny-ingress"}, &np); err != nil {
		t.Fatalf("default-deny policy not created: %v", err)
	}

	var got platformv1.DevEnvironment
	if err := c.Get(ctx, req.NamespacedName, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != platformv1.PhaseReady {
		t.Errorf("phase = %q, want Ready", got.Status.Phase)
	}
	if got.Status.Namespace != ns {
		t.Errorf("status.namespace = %q, want %q", got.Status.Namespace, ns)
	}
}

func TestReconcileIsIdempotent(t *testing.T) {
	ctx := context.Background()
	r, _ := newTestReconciler(t, newEnv("api", time.Hour, "small"))
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: "api"}}
	for i := 0; i < 3; i++ {
		if _, err := r.Reconcile(ctx, req); err != nil {
			t.Fatalf("reconcile #%d: %v", i+1, err)
		}
	}
}

func TestReconcileRejectsInvalidSize(t *testing.T) {
	ctx := context.Background()
	r, c := newTestReconciler(t, newEnv("bad", time.Hour, "huge"))
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: "bad"}}

	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatalf("invalid spec must not return an error (no retry loop): %v", err)
	}
	var got platformv1.DevEnvironment
	if err := c.Get(ctx, req.NamespacedName, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != platformv1.PhaseFailed {
		t.Errorf("phase = %q, want Failed", got.Status.Phase)
	}
	var nsObj corev1.Namespace
	if err := c.Get(ctx, types.NamespacedName{Name: "env-bad"}, &nsObj); !apierrors.IsNotFound(err) {
		t.Errorf("namespace must not be created for an invalid spec, err = %v", err)
	}
}

func TestReconcileRefusesToAdoptForeignNamespace(t *testing.T) {
	ctx := context.Background()
	foreign := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "env-taken"}}
	r, _ := newTestReconciler(t, foreign, newEnv("taken", time.Hour, "small"))
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: "taken"}}

	if _, err := r.Reconcile(ctx, req); err == nil {
		t.Fatal("expected an error when the namespace exists and is not managed by envctl")
	}
}

func TestExpiredEnvironmentIsDeleted(t *testing.T) {
	ctx := context.Background()
	env := newEnv("old", time.Hour, "small")
	env.CreationTimestamp = metav1.NewTime(time.Now().Add(-2 * time.Hour))
	env.Finalizers = []string{Finalizer}
	r, c := newTestReconciler(t, env)
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: "old"}}

	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	var got platformv1.DevEnvironment
	err := c.Get(ctx, req.NamespacedName, &got)
	if err != nil {
		t.Fatalf("object should still exist while its finalizer is present: %v", err)
	}
	if got.DeletionTimestamp.IsZero() {
		t.Error("expired environment should have a deletionTimestamp")
	}
}

func TestDeleteCleansUpNamespaceAndReleasesFinalizer(t *testing.T) {
	ctx := context.Background()
	r, c := newTestReconciler(t, newEnv("temp", time.Hour, "small"))
	req := ctrl.Request{NamespacedName: types.NamespacedName{Name: "temp"}}

	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatalf("provision: %v", err)
	}
	var env platformv1.DevEnvironment
	if err := c.Get(ctx, req.NamespacedName, &env); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, &env); err != nil {
		t.Fatal(err)
	}

	// Cleanup may take more than one pass (namespace deletion is asynchronous).
	for i := 0; i < 4; i++ {
		if _, err := r.Reconcile(ctx, req); err != nil {
			t.Fatalf("cleanup reconcile #%d: %v", i+1, err)
		}
	}

	var nsObj corev1.Namespace
	if err := c.Get(ctx, types.NamespacedName{Name: "env-temp"}, &nsObj); !apierrors.IsNotFound(err) {
		t.Errorf("namespace should be deleted, err = %v", err)
	}
	err := c.Get(ctx, req.NamespacedName, &env)
	if !apierrors.IsNotFound(err) {
		t.Errorf("DevEnvironment should be gone after finalizer release, err = %v", err)
	}
}
