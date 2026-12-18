# 0001 — ext capability packages + lifecycle discovery and close order fixes

- Status: implemented
- Date: 2026-12-19
- Owner: lead
- Related: eino-ioc experiments; DSH/Cordis plugin-model study

## Summary

Four capabilities that proved useful in eino-ioc are promoted to opt-in `ext` packages of ioc: reversible effects, typed events, and layered assembly. Two lifecycle issues found while using ioc are fixed in core: context-aware-only runners/closers are not discovered, and closer order is neither deterministic nor reversible.

## Goals / Non-goals

Goals:
- `ext/effect`: a Cordis-style reversible Scope that composes with the existing Closer lifecycle.
- `ext/events`: typed emit, waterfall, bail and serial dispatchers, all with disposers.
- `ext/assembly`: bundle/profile/patch layering plus a factory Build that feeds `app.SetComponents`.
- Accept components that implement only `RunWithContext` / `CloseWithContext`.
- Give closers a deterministic reverse order and preserve context propagation.

Non-goals:
- No Eino or transport dependencies; these packages are generic ioc extensions.
- No change to injection, post-processor ordering, Init/AfterPropertiesSet ordering or constructor policy.
- No hot reload, dynamic plugin tree or child scopes.
- No changes to the ApplicationEvent system.

## Contract A — ext/effect

Package `github.com/go-kid/ioc/ext/effect`.
- `Scope` zero value is usable; `NewScope()` is a convenience. `Add(func()) func()` and `AddE(Cleanup) func()` register cleanups. The returned disposer is idempotent and removes the cleanup before Close.
- `Close()` / `CloseWithContext(ctx)` are idempotent and run remaining cleanups in reverse registration order (LIFO), continuing after errors and joining them. `CloseWithContext` stops before the next cleanup when the context is done and returns the context error.
- Adding after Close runs the cleanup immediately.
- `*Scope` implements ioc’s CloserComponent and CloserComponentWithContext; embedding it in a component lets ioc call `CloseWithContext` automatically at `App.Close`. It is opt-in: nothing changes unless a component embeds a Scope.

## Contract B — ext/events

Package `github.com/go-kid/ioc/ext/events`.
- `Event[T]`: `On` (returns disposer), `Prepend`, `Emit` (handlers in order, first error stops), `EmitParallel` (all handlers, joined errors).
- `Waterfall[T]`: `On`, `Prepend`, `Run(ctx, *T)`. Handler is `func(ctx, *T, next func(context.Context) error) error`; not calling next short-circuits downstream handlers. First registration is outermost.
- `Bail[T,R]`: `On`, `Run` → `(R, bool, error)`; first handler returning stop=true wins; later handlers do not run.
- `Serial[T,R]`: `On`, `Run` runs handlers in order on the same input and returns the last result; first error stops.
- Handlers returning errors stop the chain. A dispatcher instance is a normal Go value and can be an ioc component injected by its concrete generic type.

## Contract C — ext/assembly

Package `github.com/go-kid/ioc/ext/assembly`.
- `Line{ID, Module, Enabled *bool, Config map[string]any}`; omitted Enabled means true. `Bundle{Name, Lines}`, `Profile{Name, Bundles, Patch}`; `Profile.Resolve()` concatenates bundles in order and applies patches. Duplicate IDs are errors; source bundles are not mutated.
- Ops: insert (after/before anchor, default append), update (merge Config deeply; change Module/Enabled), replace, remove, enable, disable. Unknown op, missing anchor or missing id is an error.
- `ParseBundle` / `ParsePatch` read YAML (top-level `patch:` list for patches). `Build(ctx, lines, factories)` calls the factory only for enabled lines, rejects a missing factory/nil component, and returns `[]any` ready for `app.SetComponents`.

## Contract D — context-aware-only lifecycle discovery

- A component implementing only `definition.ApplicationRunnerWithContext` must be discovered and called with the run context.
- A component implementing only `definition.CloserComponentWithContext` must be discovered and called with the close context.
- A component implementing both the base and WithContext method is called exactly once, using the WithContext form (current precedence is preserved).
- Ordering via `definition.Ordered` / `definition.Priority` still applies to both legacy and context-aware runners.
- Existing components and package APIs (`ApplicationRunners`, `CloserComponents`) remain valid.

## Contract E — deterministic, reverse closer order

- Closers are sorted with `framework_helper.SortOrderedComponents` and invoked in reverse of that order, sequentially. Higher Ordered values close earlier; unordered closers close before ordered ones when reversing the sort.
- The shutdown context (including `SetShutdownTimeout`) is passed to every context-aware closer.
- An error from one closer is logged and does not stop remaining closers.
- This changes documented behaviour: closers were previously invoked concurrently. Unordered close order is unspecified, so callers needing a defined order should implement Ordered.
- Runners keep their existing ascending sorted order; only closers use reverse.

## Acceptance criteria

| ID | Criterion | Test |
|---|---|---|
| AC-1 | Scope cleanup: LIFO, idempotent, disposer removes, errors joined, Add-after-Close immediate | ext/effect tests |
| AC-2 | Embedded *effect.Scope auto-closes when ioc App closes | TestScopeEmbeddedInIOCComponentClosesWithApp |
| AC-3 | Event order/prepend/dispose/error stop and parallel emit | events tests |
| AC-4 | Waterfall ordering, short-circuit, prepend; Bail first stop; Serial last result | events tests |
| AC-5 | Dispatcher instance injects into an ioc component by type | TestTypedEventIsAnIOCComponent |
| AC-6 | Bundle/profile resolve, deep merge, non-mutation, patch ops, YAML parse, Build filters disabled | assembly tests |
| AC-7 | Context-only runner and closer are called with ctx; both-implementers call WithContext exactly once | lifecycle tests |
| AC-8 | Closers execute in reverse Ordered order (sequential); context passed; error logged and others still run | lifecycle tests |
| AC-9 | Existing suite passes: go test ./... -count=1, go vet ./... | CI/local log |

## Compatibility and breaking changes

- Additive: new packages and new App fields (`ApplicationRunnersWithContext`, `CloserComponentsWithContext`).
- Behaviour change: closer components now run sequentially in reverse sorted order rather than concurrently. Unordered close order was never guaranteed; docs/skills are updated.
- No change to runner order or to lifecycle call order for Init/AfterPropertiesSet/post-processors.

## Test plan

- ext/effect: Scope unit tests + embedding/Close integration test.
- ext/events: ordering, dispose, short-circuit, bail/serial, ioc injection test.
- ext/assembly: resolve/patch/errors/yaml/build tests.
- unittest/component/life_cycle_test: context-only and dual lifecycle, closer reverse order, error continuation.
- Full go test ./... -count=1 and go vet ./....

## Implementation notes

- `ext/effect`, `ext/events`, `ext/assembly`: added with package tests; imports use `github.com/go-kid/ioc/ext/*`.
- `app/app.go`: added `ApplicationRunnersWithContext` and `CloserComponentsWithContext` fields; `callRunners` merges legacy + context-aware slices, skips a legacy duplicate that also implements the WithContext form, sorts with `framework_helper.SortOrderedComponents`, then calls the context form once.
- `CloseWithContext` now delegates to `closeCloserComponents`: same merge/dedupe, sorts with the same helper, iterates in reverse sequentially; the shutdown context is passed to context-aware closers and errors are logged without stopping later closers.
- New tests: `unittest/component/life_cycle_test/context_discovery_test.go`; ext package tests.
- Docs: `docs/sdd.md`, `docs/specs/TEMPLATE.md`, `AGENTS.md`, README.md + README_zh.md, ioc-dev/ioc-debug skills and lifecycle reference.
- All acceptance criteria are covered by tests; no deviation from the contract.

## Close-out

- PR: https://github.com/go-kid/ioc/pull/5
- Squash commit: `89ad80c` (merged 2026-12-18)
- CI: `go test -race ./...`, coverage 75% gate, `go vet ./...`, `go build ./...` PASS
- Skill validation: `skill-creator/quick_validate.py` → `ioc-dev`, `ioc-debug`, `ioc-test` all valid
