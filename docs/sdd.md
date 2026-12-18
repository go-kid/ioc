# Spec-Driven Development (SDD) for go-kid/ioc

go-kid/ioc is a small runtime DI framework. Most changes affect behaviour users observe through a tag, an interface, an ordering rule or the startup/shutdown lifecycle. SDD makes those rules explicit **before** code is written.

## When a spec is required

- a public API, tag or resolution semantic (`wire`, `value`, `prop`, `prefix`, `func`, selection...);
- lifecycle ordering, scope, shutdown, post-processor order or configuration binding;
- a new package under `ext/` or a new extension interface;
- any behaviour change that existing users could observe.

Docs, typo fixes and test-only refactors do not need a full spec.

## Workflow

1. **Draft** — copy `docs/specs/TEMPLATE.md` to `docs/specs/NNNN-short-name.md`.
2. **Contract first** — write observable behaviour, ordering, errors and acceptance criteria before implementation. Say what, not how.
3. **Agree** — review the spec; new findings go into it rather than a verbal side channel.
4. **Implement** — the smallest change that satisfies the acceptance criteria. No incidental API or lifecycle changes.
5. **Verify** — map every acceptance criterion to a test; run `gofmt`, `go vet ./...` and `go test ./... -count=1`.
6. **Close** — mark the spec implemented with commit and test references; record deviations. Audit README.md + README_zh.md and the repository skills.

## ioc-specific rules for every spec

- **No constructor injection.** Components are already-constructed pointers; fields are populated by tags. Constructors that need context belong in `AfterPropertiesSet(ctx)` or `Init(ctx)`.
- **Interfaces are seams.** A dependency can be injected by type, name, qualifier, `WirePrimary` or as an interface slice. Slice order must be described if it is observable (normally use `Ordered` / `Priority`).
- **Ordering is part of the contract.** `definition.Ordered` (lower first for runners and post-processors), `Priority`, and the reverse close order.
- **Extension boundary is a post-processor or an opt-in `ext` package.** State which phase it hooks (definition scan, before/after initialization, before instantiation/properties, destruction) and that it is opt-in.
- **Compatibility is additive by default.** If behaviour changes (for example whether closers run concurrently), write a Compatibility / breaking change section.
- **Errors:** describe the meaning and whether callers can match it with `errors.Is`; tests must not depend on incidental wrapped wording.
- **Tests:** use `app.SetComponents` (never leaked global `ioc.Register`), `ioc.RunTest` / `ioc.RunErrorTest`, `loader.NewRawLoader` and testify. Assert observable behaviour; add negative cases.
- **Docs:** when user-visible behaviour or extension usage changes, update README.md and README_zh.md together and audit `skills/`.

## The spec template

Use `docs/specs/TEMPLATE.md`. A micro-change (a tiny internal bug fix) may use only the Summary, Behaviour and Acceptance criteria parts.

## Reference

- Example: `docs/specs/0001-ext-effect-events-assembly-lifecycle.md`
- Existing architecture contract: `AGENTS.md`
