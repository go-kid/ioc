# 0003 — Configuration hot reload

- Status: draft (TODO, not scheduled)
- Date: 2026-12-30
- Owner: Fulin.Wang
- Related: 0002 placeholders in configuration values; replaces `github.com/go-kid/vinculum`, `vinculum-local`, `vinculum-agollo`

## Summary

Configuration is bound once at startup. Deployments that restart pods on configuration change need nothing more; this spec covers the case where a value must change without a restart (feature flags, rate limits). The experimental `go-kid/vinculum` libraries implemented hot reload outside the container and are not production-safe (review on 2026-12-30): `-race` reports 19 data races, refresh errors `Panicf` inside goroutines and kill the process, partial `binder.Set` of a scope drops sibling keys and leaves deleted keys behind, fields are written by reflection while business goroutines read them, file watching misses Kubernetes ConfigMap `..data` symlink swaps and editor rename-saves, and `vinculum-agollo` panics when no marshaller is passed. Reload needs the container's own load → merge → resolve → bind → validate pipeline, so the engine moves into ioc; configuration sources stay in adapter modules. vinculum is retired once this ships.

## Goals / Non-goals

Goals:
- Full-snapshot reload: re-run every loader into a fresh binder and resolve placeholders (0002), so deletions and `${}` references follow automatically.
- All-or-nothing commit: bind and validate the new snapshot off to the side; on any failure log, keep the current configuration and continue running.
- Opt-in, race-free consumption; components that do not opt in keep startup-only binding.
- Small source contract so file, Apollo, Nacos or etcd adapters live outside ioc without new core dependencies.

Non-goals:
- Mutating ordinary `prefix` / `value` / `prop` fields in place.
- Re-creating components, re-running `Init` / `AfterPropertiesSet`, or re-wiring dependencies.
- Incremental key patches from sources.
- Ordering guarantees across independent applications or pods.

## Contract (proposed, to be finalized before implementation)

### Consumption

- `configure.Dynamic[T]`: a field `Runtime *configure.Dynamic[RuntimeConfig] \`prefix:"Runtime"\`` is bound at startup like `prefix` and holds an immutable snapshot. `Get() T` returns the current snapshot (backed by `atomic.Pointer`, safe for concurrent use). Callers must treat the returned value, including its maps and slices, as read-only.
- Change callback: a component implementing `OnConfigurationChanged(ctx, event)` is called after a successful commit, sequentially in `Ordered` / `Priority` order, for rebuilding resources (for example reconnecting a client). The event exposes the changed configuration paths; a callback error is logged and does not roll back the commit or stop other callbacks.
- Plain fields are untouched by reload. Documentation states that a plain field never changes after startup.

### Reload

- `Configure.Reload(ctx) error` (name to confirm) runs: all loaders in order into a new binder → placeholder resolution → decode every `Dynamic[T]` into a new value and run its validation → swap the binder and every `Dynamic[T]` pointer → invoke change callbacks.
- Any failure before the swap returns an error, logs it, and leaves configuration, `Dynamic[T]` values and callbacks untouched. No panic, no process exit.
- Reloads are serialized; a trigger that arrives during a reload coalesces into one more reload after it.
- A reload that produces no change in the merged configuration does not swap or call callbacks.
- `Get` on `Configure` after a commit returns new values; runtime `Set` overrides do not survive a reload.
- Reload stops when the application closes; no goroutine outlives `App.Close`.

### Source adapters

- Adapter contract: a loader plus a trigger, e.g. `Watch(ctx context.Context, notify func()) error`; the adapter only signals, ioc reloads every loader. Adapters never push partial key sets.
- File adapter: watch the parent directory and resolve the real path so ConfigMap `..data` swaps and rename-saves are seen; debounce bursts; keep watching after remove/create.
- Apollo adapter: on change notification, fetch full namespaces; parse yaml/json namespace `content`; define namespace merge order; on reconnect, reload in full. Do not panic on missing options.

## Acceptance criteria

- [ ] AC-1: a changed value is visible through `Dynamic[T].Get` and `Configure.Get` after `Reload`; sibling keys are unchanged.
- [ ] AC-2: a key removed from the source is removed or reverts to its default after reload.
- [ ] AC-3: a value referencing `${other}` updates when only `other` changes.
- [ ] AC-4: a parse error, decode error, validation error or unresolvable placeholder leaves every `Dynamic[T]` and `Configure.Get` value unchanged, returns an error and keeps the process running.
- [ ] AC-5: concurrent `Get` during repeated reloads passes `go test -race`; readers see either the full old or full new snapshot.
- [ ] AC-6: change callbacks run once per commit in order with the changed paths; a failing callback does not stop the others.
- [ ] AC-7: a no-op reload calls no callbacks.
- [ ] AC-8: plain `prefix` / `value` fields keep their startup values after reload.
- [ ] AC-9: triggers during a reload coalesce; no goroutine leak after `App.Close` (goroutine count check).
- [ ] AC-10: file adapter detects a ConfigMap-style `..data` symlink swap and a rename-save, and debounces a burst into one reload.
- [ ] AC-11: Apollo adapter reloads the full namespace set on change and on reconnect; construction without optional arguments does not panic.

## Compatibility and risks

- Additive: new types and an opt-in method; existing binding is unchanged.
- `Binder` may need a way to create a fresh empty instance for the side snapshot (for example a binder factory option); custom binders must implement it to support reload.
- Snapshot values containing maps or slices can be mutated by careless callers; consider documenting or deep-copying on decode.
- vinculum users migrate from `refreshScope` / `RefreshScopeComponent.OnScopeChange` to `Dynamic[T]` / the change callback; the vinculum repositories are archived with a pointer to this release. No in-house project currently depends on them.

## Test plan

- unit: reload pipeline with raw loaders whose content changes between calls; error injection at each stage.
- concurrency: `-race` readers vs. reload loop.
- lifecycle: callbacks order, close stops watchers, goroutine leak check.
- adapters: temp-dir symlink swap and rename-save for the file adapter; fake Apollo client for the Apollo adapter.

## Implementation notes

Open questions to settle before implementation:
- Method and type names (`Reload`, `Dynamic[T]`, callback interface).
- Whether `Dynamic[T]` binds through a tag or by type detection on `prefix`.
- Where adapters live (ioc `ext/` sub-modules with their own go.mod vs. separate repositories).

## Close-out

- Commit: —
- Tests: —
- Follow-ups: archive `go-kid/vinculum`, `vinculum-local`, `vinculum-agollo`.
