# Copilot Instructions

This repository contains the `kubeoptix-operator` Go operator (Kubernetes / Red Hat OpenShift) and its deployment/CRD assets.

## Strict Output & Anti-Verbosity Rules (HIGHEST PRIORITY)

- **No narration:** Do NOT explain what you are about to do, what you read, or what you changed unless explicitly asked.
- **No summaries or fluff:** Do NOT write introductory greetings, transitions, apologies, recaps, bulleted summaries of edits, or "Next steps" / "Let me know if..." closings.
- **No unsolicited prompts/questions:** Do NOT ask follow-up questions or suggest optional improvements when the task is clear. Execute directly.
- **Surgical edits only:** Return only diffs or modified functions/methods. Never reprint unchanged code or entire files unless requested.
- **Final response limit:** After applying edits and running validation, respond **strictly** with:
  1. Changed files (1 line per path, no descriptions).
  2. Validation command(s) + `PASS`/`FAIL`.
  3. Blockers/errors (only if any exist).

## Context & Token Discipline

- Keep context minimal; inspect only the smallest relevant file set (`cmd/`, `api/`, `internal/`, `pkg/`, `controllers/`, `go.mod`).
- Inspect `config/`, `bundle/`, `helm/`, `Containerfile`, or `Makefile` only when the task explicitly involves manifests, CRDs, OLM bundle, Helm, container build, or deploy.
- **Ignore strictly:**
  - **Build, vendor & caches:** `bin/`, `vendor/`, `cover.out`, `*.out`, `*.test`, `*.prof`, `.cache/`.
  - **Generated & lock/checksum files:** `zz_generated.deepcopy.go` (do not edit manually; regenerate via `make generate` when API types change), `go.sum`, `config/crd/bases/*` (edit markers in `api/`, not generated YAML), `bundle/manifests/*`.
  - **VCS, IDE & dumps:** `.git/`, `.github/` (unless asked), `.vscode/`, `.idea/`, `*.tar`, `*.tar.gz`, large YAML dumps, and Base64 strings.

## Go & Operator Conventions

- **Code style:** Idiomatic Go (`gofmt` / `go vet` clean), small focused functions, explicit error wrapping (`fmt.Errorf("...: %w", err)`), never swallow errors silently.
- **Context & concurrency:** Always propagate `ctx context.Context` through reconcilers, client calls, and helpers. Avoid unbounded goroutines and race conditions.
- **Comments:** Write comments in English; explain *why*, not *what*. Zero obvious boilerplate.
- **Controller / Reconciler rules (`controller-runtime`):**
  - Keep `Reconcile` idempotent and level-triggered.
  - Handle finalizers safely so deletion never deadlocks or leaks cluster resources.
  - Use `Status().Update()` / `Status().Patch()` separately from spec updates; emit clear Events and Conditions.
  - Never perform blocking calls or mutate shared caches without proper copying (`DeepCopy`).
- **Security & OpenShift (`restricted-v2` SCC):**
  - Never log secrets, API keys, bearer tokens, or full sensitive CR payloads.
  - Follow least-privilege RBAC markers (`//+kubebuilder:rbac:...`) — never grant wildcard `*` permissions unnecessarily.
  - Containers must be multi-stage (UBI minimal/micro when applicable), run non-root (`runAsNonRoot: true`, `allowPrivilegeEscalation: false`, `capabilities.drop: ["ALL"]`, `seccompProfile: RuntimeDefault`), and stay compatible with arbitrary OpenShift UIDs.
- **Stateful safety:** Never delete PVCs or live runtime Secrets automatically during reconciliation or cleanup.

## Validation

- **Go changes:** `go vet ./...` and `go test ./...` (use focused package path like `go test ./internal/...` when iterating).
- **API / RBAC marker changes:** Run `make generate manifests` (only when `api/` or `+kubebuilder` markers changed).
- **Container / Helm changes:** `helm lint <chart>` when Helm charts exist and are modified.
```[cite: 1, 3]

Se quiser, também te passo o prompt curto no mesmo molde para resolver issues nesse repositório.