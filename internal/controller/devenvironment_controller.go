package controller

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"

	platformv1 "github.com/udaymanaguli/k8s-dev-environment-controller/api/v1alpha1"
)

const (
	// Finalizer guarantees cleanup runs before a DevEnvironment disappears.
	Finalizer = "platform.envctl.io/cleanup"

	LabelManagedBy   = "app.kubernetes.io/managed-by"
	LabelEnvironment = "platform.envctl.io/environment"
	AnnotationOwner  = "platform.envctl.io/owner"

	QuotaName       = "envctl-quota"
	LimitRangeName  = "envctl-defaults"
	RoleBindingName = "envctl-owner-admin"
	ServiceAccount  = "workload"

	conditionReady = "Ready"
)

// ArgoApplicationGVK is the Argo CD Application kind, handled as unstructured
// so the controller has no compile-time dependency on Argo CD.
var ArgoApplicationGVK = schema.GroupVersionKind{Group: "argoproj.io", Version: "v1alpha1", Kind: "Application"}

// DevEnvironmentReconciler reconciles DevEnvironment objects.
type DevEnvironmentReconciler struct {
	client.Client
	Scheme        *runtime.Scheme
	ArgoNamespace string
}

// Reconcile drives a DevEnvironment toward its desired state.
func (r *DevEnvironmentReconciler) Reconcile(ctx context.Context, req ctrl.Request) (res ctrl.Result, err error) {
	logger := log.FromContext(ctx)
	defer func() {
		if err != nil {
			reconcileErrors.Inc()
		}
	}()

	var env platformv1.DevEnvironment
	if err := r.Get(ctx, req.NamespacedName, &env); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	defer r.updateGauge(ctx)

	if !env.DeletionTimestamp.IsZero() {
		return r.finalize(ctx, &env)
	}

	if !controllerutil.ContainsFinalizer(&env, Finalizer) {
		controllerutil.AddFinalizer(&env, Finalizer)
		if err := r.Update(ctx, &env); err != nil {
			return ctrl.Result{}, err
		}
		createdTotal.Inc()
	}

	ns := NamespaceName(env.Name)

	if err := ValidateTTL(env.Spec.TTL.Duration); err != nil {
		return r.invalid(ctx, &env, ns, err)
	}
	hard, err := SizeFor(env.Spec.Size)
	if err != nil {
		return r.invalid(ctx, &env, ns, err)
	}

	expires := ExpiresAt(env.CreationTimestamp.Time, env.Spec.TTL.Duration)
	remaining := time.Until(expires)
	if remaining <= 0 {
		logger.Info("TTL expired, deleting environment", "environment", env.Name)
		if err := r.Delete(ctx, &env); err != nil && !apierrors.IsNotFound(err) {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	note, err := r.ensureAll(ctx, &env, ns, hard)
	if err != nil {
		_ = r.setStatus(ctx, &env, platformv1.PhaseFailed, ns, &expires, metav1.ConditionFalse, "ReconcileFailed", err.Error())
		return ctrl.Result{}, err
	}

	msg := "environment is ready"
	if note != "" {
		msg += "; " + note
	}
	if err := r.setStatus(ctx, &env, platformv1.PhaseReady, ns, &expires, metav1.ConditionTrue, "Provisioned", msg); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: remaining}, nil
}

// invalid records a permanent spec error. It does not requeue: the user must fix the spec.
func (r *DevEnvironmentReconciler) invalid(ctx context.Context, env *platformv1.DevEnvironment, ns string, cause error) (ctrl.Result, error) {
	err := r.setStatus(ctx, env, platformv1.PhaseFailed, ns, nil, metav1.ConditionFalse, "InvalidSpec", cause.Error())
	return ctrl.Result{}, err
}

func (r *DevEnvironmentReconciler) setStatus(ctx context.Context, env *platformv1.DevEnvironment, phase, ns string,
	expires *time.Time, status metav1.ConditionStatus, reason, msg string) error {
	env.Status.Phase = phase
	env.Status.Namespace = ns
	if expires != nil {
		t := metav1.NewTime(*expires)
		env.Status.ExpiresAt = &t
	}
	meta.SetStatusCondition(&env.Status.Conditions, metav1.Condition{
		Type:               conditionReady,
		Status:             status,
		Reason:             reason,
		Message:            msg,
		ObservedGeneration: env.Generation,
	})
	return r.Status().Update(ctx, env)
}

// ensureAll creates or updates every object that makes up the environment.
// It returns a human-readable note for non-fatal issues (e.g. Argo CD not installed).
func (r *DevEnvironmentReconciler) ensureAll(ctx context.Context, env *platformv1.DevEnvironment, ns string, hard corev1.ResourceList) (string, error) {
	lbls := map[string]string{LabelManagedBy: "envctl", LabelEnvironment: env.Name}

	nsObj := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}
	if err := r.apply(ctx, nsObj, "namespace", func() error {
		if nsObj.ResourceVersion != "" && nsObj.Labels[LabelManagedBy] != "envctl" {
			return fmt.Errorf("namespace %q already exists and is not managed by envctl", ns)
		}
		nsObj.Labels = mergeMaps(nsObj.Labels, lbls, map[string]string{"pod-security.kubernetes.io/enforce": "baseline"})
		nsObj.Annotations = mergeMaps(nsObj.Annotations, map[string]string{AnnotationOwner: env.Spec.Owner})
		return controllerutil.SetControllerReference(env, nsObj, r.Scheme)
	}); err != nil {
		return "", err
	}

	rq := &corev1.ResourceQuota{ObjectMeta: metav1.ObjectMeta{Name: QuotaName, Namespace: ns}}
	if err := r.apply(ctx, rq, "resourcequota", func() error {
		rq.Labels = mergeMaps(rq.Labels, lbls)
		rq.Spec.Hard = hard
		return nil
	}); err != nil {
		return "", err
	}

	lr := &corev1.LimitRange{ObjectMeta: metav1.ObjectMeta{Name: LimitRangeName, Namespace: ns}}
	if err := r.apply(ctx, lr, "limitrange", func() error {
		lr.Labels = mergeMaps(lr.Labels, lbls)
		lr.Spec.Limits = []corev1.LimitRangeItem{{
			Type: corev1.LimitTypeContainer,
			Default: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("500m"),
				corev1.ResourceMemory: resource.MustParse("512Mi"),
			},
			DefaultRequest: corev1.ResourceList{
				corev1.ResourceCPU:    resource.MustParse("100m"),
				corev1.ResourceMemory: resource.MustParse("128Mi"),
			},
		}}
		return nil
	}); err != nil {
		return "", err
	}

	sa := &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: ServiceAccount, Namespace: ns}}
	if err := r.apply(ctx, sa, "serviceaccount", func() error {
		sa.Labels = mergeMaps(sa.Labels, lbls)
		return nil
	}); err != nil {
		return "", err
	}

	rb := &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: RoleBindingName, Namespace: ns}}
	if err := r.apply(ctx, rb, "rolebinding", func() error {
		rb.Labels = mergeMaps(rb.Labels, lbls)
		rb.RoleRef = rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: "admin"}
		rb.Subjects = []rbacv1.Subject{{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: env.Spec.Owner}}
		return nil
	}); err != nil {
		return "", err
	}

	denyAll := &networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: "default-deny-ingress", Namespace: ns}}
	if err := r.apply(ctx, denyAll, "networkpolicy/default-deny-ingress", func() error {
		denyAll.Labels = mergeMaps(denyAll.Labels, lbls)
		denyAll.Spec = networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
		}
		return nil
	}); err != nil {
		return "", err
	}

	sameNS := &networkingv1.NetworkPolicy{ObjectMeta: metav1.ObjectMeta{Name: "allow-same-namespace", Namespace: ns}}
	if err := r.apply(ctx, sameNS, "networkpolicy/allow-same-namespace", func() error {
		sameNS.Labels = mergeMaps(sameNS.Labels, lbls)
		sameNS.Spec = networkingv1.NetworkPolicySpec{
			PodSelector: metav1.LabelSelector{},
			PolicyTypes: []networkingv1.PolicyType{networkingv1.PolicyTypeIngress},
			Ingress: []networkingv1.NetworkPolicyIngressRule{{
				From: []networkingv1.NetworkPolicyPeer{{PodSelector: &metav1.LabelSelector{}}},
			}},
		}
		return nil
	}); err != nil {
		return "", err
	}

	if env.Spec.Repo != nil {
		if err := r.ensureArgoApp(ctx, env, ns); err != nil {
			if meta.IsNoMatchError(err) {
				return "repo ignored: Argo CD Application CRD is not installed", nil
			}
			return "", fmt.Errorf("argocd application: %w", err)
		}
	}
	return "", nil
}

func (r *DevEnvironmentReconciler) ensureArgoApp(ctx context.Context, env *platformv1.DevEnvironment, ns string) error {
	app := newArgoApp(r.ArgoNamespace, ns)
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, app, func() error {
		rev, path := env.Spec.Repo.Revision, env.Spec.Repo.Path
		if rev == "" {
			rev = "HEAD"
		}
		if path == "" {
			path = "."
		}
		spec := map[string]interface{}{
			"project": "default",
			"source": map[string]interface{}{
				"repoURL":        env.Spec.Repo.URL,
				"targetRevision": rev,
				"path":           path,
			},
			"destination": map[string]interface{}{
				"server":    "https://kubernetes.default.svc",
				"namespace": ns,
			},
			"syncPolicy": map[string]interface{}{
				"automated": map[string]interface{}{"prune": true, "selfHeal": true},
			},
		}
		if err := unstructured.SetNestedMap(app.Object, spec, "spec"); err != nil {
			return err
		}
		return controllerutil.SetControllerReference(env, app, r.Scheme)
	})
	return err
}

func newArgoApp(argoNamespace, name string) *unstructured.Unstructured {
	app := &unstructured.Unstructured{}
	app.SetGroupVersionKind(ArgoApplicationGVK)
	app.SetName(name)
	app.SetNamespace(argoNamespace)
	return app
}

// finalize removes everything the environment created, then releases the finalizer.
// It only deletes a namespace that carries this environment's labels.
func (r *DevEnvironmentReconciler) finalize(ctx context.Context, env *platformv1.DevEnvironment) (ctrl.Result, error) {
	if !controllerutil.ContainsFinalizer(env, Finalizer) {
		return ctrl.Result{}, nil
	}
	ns := NamespaceName(env.Name)

	if env.Spec.Repo != nil {
		app := newArgoApp(r.ArgoNamespace, ns)
		if err := r.Delete(ctx, app); err != nil && !apierrors.IsNotFound(err) && !meta.IsNoMatchError(err) {
			return ctrl.Result{}, fmt.Errorf("deleting argocd application: %w", err)
		}
	}

	var nsObj corev1.Namespace
	err := r.Get(ctx, types.NamespacedName{Name: ns}, &nsObj)
	switch {
	case apierrors.IsNotFound(err):
		// already gone
	case err != nil:
		return ctrl.Result{}, err
	case nsObj.Labels[LabelEnvironment] != env.Name || nsObj.Labels[LabelManagedBy] != "envctl":
		// not ours; leave it alone
	default:
		if nsObj.DeletionTimestamp.IsZero() {
			if err := r.Delete(ctx, &nsObj); err != nil && !apierrors.IsNotFound(err) {
				return ctrl.Result{}, err
			}
		}
		// Namespace deletion is asynchronous; wait until it is really gone.
		return ctrl.Result{RequeueAfter: 3 * time.Second}, nil
	}

	controllerutil.RemoveFinalizer(env, Finalizer)
	if err := r.Update(ctx, env); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	deletedTotal.Inc()
	return ctrl.Result{}, nil
}

func (r *DevEnvironmentReconciler) apply(ctx context.Context, obj client.Object, what string, mutate func() error) error {
	if _, err := controllerutil.CreateOrUpdate(ctx, r.Client, obj, mutate); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

func (r *DevEnvironmentReconciler) updateGauge(ctx context.Context) {
	var list platformv1.DevEnvironmentList
	if err := r.List(ctx, &list); err != nil {
		return
	}
	counts := map[string]float64{"Pending": 0, "Ready": 0, "Failed": 0, "Terminating": 0}
	for i := range list.Items {
		e := &list.Items[i]
		phase := e.Status.Phase
		switch {
		case !e.DeletionTimestamp.IsZero():
			phase = "Terminating"
		case phase == "":
			phase = platformv1.PhasePending
		}
		counts[phase]++
	}
	for phase, n := range counts {
		environmentsGauge.WithLabelValues(phase).Set(n)
	}
}

func mergeMaps(maps ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// SetupWithManager registers the controller with the manager.
func (r *DevEnvironmentReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&platformv1.DevEnvironment{}).
		Owns(&corev1.Namespace{}).
		Complete(r)
}
