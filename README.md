# Kubernetes Dev Environment Controller

Self-service Kubernetes dev environments. A Go controller and CLI turn a `DevEnvironment` resource into a quota-limited namespace with ingress controls and an owner. The controller deletes the namespace when the environment's TTL expires.

```
$ envctl create --name payments-dev --size small --ttl 48h
Creating environment "payments-dev"...

Environment "payments-dev" is ready
  namespace: env-payments-dev
  owner:     alice
  expires:   2026-12-04T15:04:05Z (in 47h59m58s)
```

## What it provisions

For each `DevEnvironment` the controller creates, and keeps reconciled:

| Resource | Purpose |
|---|---|
| Namespace `env-<name>` | Isolation boundary, labeled and annotated with the owner, `baseline` Pod Security enforced |
| ResourceQuota | CPU, memory and pod caps from the `size` (small or medium) |
| LimitRange | Default requests and limits so pods are admitted under the quota |
| RoleBinding | Gives the owner the built-in `admin` role in that namespace only |
| ServiceAccount `workload` | Default identity for the environment's workloads |
| NetworkPolicies | Default-deny ingress, allow traffic within the namespace |
| Argo CD Application (optional) | Deploys `spec.repo` into the namespace with automated sync |

## Architecture

```mermaid
flowchart LR
    CLI[envctl CLI] -->|create / list / delete| API[(Kubernetes API)]
    API --> CTRL[envctl controller]
    CTRL -->|reconcile| NS[Namespace + quota + RBAC + NetworkPolicies]
    CTRL -->|optional| ARGO[Argo CD Application]
    CTRL -->|/metrics| PROM[Prometheus]
    PROM --> GRAF[Grafana dashboard + alerts]
    CTRL -. TTL expiry .-> DEL[Delete DevEnvironment]
    DEL -->|finalizer| CLEAN[Delete namespace, release finalizer]
```

## Design decisions

- **Finalizer-based cleanup.** A finalizer blocks deletion of the `DevEnvironment` until the namespace (and Argo CD Application) are actually gone. Namespace deletion is asynchronous, so the controller requeues until it is confirmed removed.
- **TTL by requeue, not polling.** After each reconcile the controller requeues for exactly the remaining lifetime. When it fires, the controller deletes the resource and the finalizer does the cleanup.
- **Never adopt or delete foreign namespaces.** If `env-<name>` already exists without envctl's labels, reconcile fails with a clear error, and cleanup skips namespaces that are not labeled for that environment.
- **Invalid specs do not retry.** A bad size or TTL sets `phase: Failed` with reason `InvalidSpec` and stops, instead of looping with backoff.
- **Least privilege.** The controller binds the `admin` ClusterRole through the RBAC `bind` verb scoped to that one role, rather than holding every permission `admin` grants.
- **Argo CD stays optional.** The Application is handled as an unstructured object, so the controller has no Argo CD dependency and reports a note if the CRD is missing.

## Quickstart (local, free)

Requirements: Go 1.22+, Docker, kind, kubectl, Helm.

```bash
make test                   # unit tests (no cluster needed)
make kind-up                # kind + Calico, builds and loads the image, installs the chart
kubectl config use-context kind-envctl
go run ./cmd/envctl create --name demo --ttl 30m
go run ./cmd/envctl list
make e2e                    # end-to-end smoke test, including a NetworkPolicy check
```

Optional extras while creating the cluster:

```bash
WITH_ARGO=1 WITH_MONITORING=1 make kind-up
```

`WITH_ARGO=1` installs Argo CD so `--repo` works. `WITH_MONITORING=1` installs kube-prometheus-stack and enables the ServiceMonitor and alert rules. Import `dashboards/envctl.json` into Grafana.

The smoke test defaults to the `kind-envctl` context. Set `ENVCTL_E2E_CONTEXT` to explicitly use another test cluster.

Use envctl on a disposable local cluster or with trusted operators. Anyone allowed to write `DevEnvironment` resources can choose the namespace admin and supply a Git source. The demo uses Argo CD's `default` project, so restrict sources, destinations, and resource kinds through a dedicated AppProject before offering Git deployments on a shared cluster. The bundled NetworkPolicies restrict ingress. Egress follows the cluster's existing policy.

NetworkPolicies are only enforced by a supporting CNI, which is why the kind config disables the default CNI and installs Calico.

## CLI

```
envctl create --name NAME [--owner USER] [--size small|medium] [--ttl 24h] [--repo URL --path PATH --revision REV]
envctl list
envctl delete --name NAME
```

## API

```yaml
apiVersion: platform.envctl.io/v1alpha1
kind: DevEnvironment
metadata:
  name: demo
spec:
  owner: alice@example.com   # gets admin in the namespace
  size: small                # small | medium
  ttl: 2h                    # 1m to 720h, from creation
  repo:                      # optional
    url: https://github.com/example/app
    path: deploy
```

## Observability

| Metric | Meaning |
|---|---|
| `envctl_environments{phase}` | Environments by phase: Pending, Ready, Failed, Terminating |
| `envctl_environments_created_total` | Environments accepted |
| `envctl_environments_deleted_total` | Environments fully cleaned up |
| `envctl_reconcile_errors_total` | Reconciles that returned an error |

Alerts (in the chart, enabled with `prometheusRule.enabled`): reconcile error burst, environment stuck in Failed, environment stuck Terminating, controller metrics missing.

## Testing

- `internal/controller`: table tests for sizing and TTL rules, plus reconciler tests against controller-runtime's fake client covering provisioning, idempotency, invalid specs, refusing foreign namespaces, TTL expiry, and finalizer cleanup.
- `hack/e2e.sh`: end-to-end against a real cluster, including verifying that default-deny blocks cross-namespace traffic.
- CI (`.github/workflows/ci.yaml`): vet, race-enabled tests, golangci-lint, Helm lint and template, image build and push to GHCR.

## Repo layout

```
api/v1alpha1/        DevEnvironment types and deepcopy
internal/controller/ reconciler, sizing and TTL rules, metrics, tests
cmd/manager/         controller entrypoint
cmd/envctl/          CLI
config/crd/          CRD (source of truth, copied into the chart)
charts/envctl/       Helm chart (deployment, RBAC, ServiceMonitor, PrometheusRule)
deploy/argocd/       Argo CD Application that deploys the controller itself
dashboards/          Grafana dashboard
hack/                kind setup and e2e scripts
```

## Roadmap

- Validating webhook for earlier, friendlier errors than controller-side validation
- TTL extension (`envctl extend --name X --by 24h`)
- Per-team quotas and an allowed-owners policy
- Auto-generated CRD and deepcopy with controller-gen
