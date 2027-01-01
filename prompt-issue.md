Leia `.github/copilot-instructions.md` antes de qualquer ação e siga todas as regras (especialmente anti-verbosidade, economia de tokens e disciplina de contexto).

Em seguida, leia e implemente com rigor a issue #<NUMERO_DA_ISSUE> no repositório `kubeoptix-operator`.

# Regras de Execução
1. **Leitura da Issue:** use `gh issue view <NUMERO_DA_ISSUE>` para obter escopo e critérios de aceite.
2. **Contexto mínimo:** inspecione apenas os arquivos diretamente afetados (`cmd/`, `api/`, `internal/`, `pkg/`, `controllers/`, `go.mod`). Ignore `bin/`, `vendor/`, `cover.out`, `*.out`, `*.test`, `.cache/`, `go.sum`, `zz_generated.deepcopy.go`, `config/crd/bases/*`, `bundle/manifests/*`, `.git/`, `.vscode/`, `.idea/` e dumps extensos.
3. **Escopo estrito e edições cirúrgicas:** altere somente o necessário para cumprir 100% dos critérios de aceite da issue.
4. **Conformidade Go & OpenShift (`restricted-v2` SCC):**
   - Idiomatic Go (`gofmt` / `go vet`), propagação de `ctx context.Context` e error wrapping (`fmt.Errorf("...: %w", err)`).
   - Reconcilers idempotentes, finalizers seguros, `Status().Update()`/`Patch()` separado do spec e RBAC mínimo (`//+kubebuilder:rbac:...`).
   - Nunca logar segredos/tokens nem remover PVCs ou Secrets de runtime.
5. **Validação obrigatória antes de encerrar:**
   - Se `api/` ou markers `+kubebuilder` mudarem: `make generate manifests`
   - Go: `go vet ./...` e `go test ./...` (ou pacote focado alterado)
   - Helm (se alterado): `helm lint <chart>`

# Formato de Saída Final (ZERO narração, ZERO explicações, ZERO perguntas)
Responda **estritamente** com:
1. Arquivos alterados (1 linha por caminho).
2. Comando(s) de validação executados + `PASS`/`FAIL`.
3. Bloqueios ou erros (somente se existirem).