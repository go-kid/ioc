# 0002 — Placeholders in configuration values

- Status: implemented
- Date: 2026-12-30
- Owner: Fulin.Wang
- Related: Spring Boot property placeholders, Kratos config resolver

## Summary

Multi-environment configuration repeats the same environment-specific fragment (for example `dev` in host names) across many keys. `${...}` was only resolved in struct tags, so configuration values could not reference each other or environment variables. After all loaders are merged, `Configure.Initialize` now resolves placeholders inside configuration values, so one value can reference another configuration path or an environment variable.

## Goals / Non-goals

Goals:
- Reference other configuration paths and environment variables from configuration values, with defaults.
- Keep the referenced type when the whole value is one placeholder (numbers, booleans, lists, maps).
- Fail startup on unresolvable or circular placeholders with errors callers can match.

Non-goals:
- No change to tag placeholders (`value`, `prop`) or `#{...}` expressions.
- No re-resolution after runtime `Binder.Set` or any hot reload.
- No join/format functions for lists in string interpolation.

## Contract

Resolution runs once in `Configure.Initialize`, after every loader payload is merged into the binder and before components are populated. Every string in the merged configuration tree, including strings inside lists and maps, is resolved; changed values are written back through `Binder.Set`.

- `${name}` resolves `name` as a configuration path through `Binder.Get` (the built-in viper binder is case-insensitive; `Kafka.addr.0` indexes a list). A nil, empty-map or empty-list value counts as absent.
- If the path is absent, the environment variable `name` is used (exact name, `os.LookupEnv`; an empty value counts as present).
- `${name:default}` falls back to `default` when both are absent. The default is split at the first colon outside nested placeholders, so `${a:http://h:8080}` defaults to `http://h:8080`.
- Names and defaults may contain nested placeholders: `${a:${b}}`, `${${keyName}}`.
- Referenced values are resolved recursively; values merged from later loaders win.
- A value that is exactly one placeholder takes the referenced value and type. Otherwise each placeholder is formatted with `fmt.Sprint` and the result is a string.
- `\${` produces a literal `${`. An unclosed `${` is kept as text.
- Errors, wrapped by `Initialize` with `resolve configuration placeholders`:
  - `configure.ErrUnresolvablePlaceholder`: one or more placeholders have no configuration path, environment variable or default. The message lists every location as `path: ${...}`, sorted, without configuration values.
  - `configure.ErrCircularPlaceholder`: a value references itself directly or through a chain; the message shows the chain.

## Acceptance criteria

- [x] AC-1: values reference other paths, including inside strings and list elements — `TestPlaceholderReferencesOtherKeys`.
- [x] AC-2: references use the merged value across loaders — `TestPlaceholderUsesMergedValuesAcrossLoaders`.
- [x] AC-3: a whole-value placeholder keeps number, bool, list and map types, resolving placeholders inside the referenced map; list elements are addressable by index — `TestPlaceholderKeepsReferencedType`, `TestPlaceholderResolvesInsideReferencedMap`.
- [x] AC-4: chains, nested defaults, empty defaults, dynamic names and defaults containing colons — `TestPlaceholderChainsAndNestedDefaults`, `TestPlaceholderDefaultMayContainColon`.
- [x] AC-5: environment variable fallback, and configuration wins over environment — `TestPlaceholderFallsBackToEnvironment`, `TestPlaceholderConfigTakesPrecedenceOverEnvironment`.
- [x] AC-6: `\${` escapes and unclosed `${` stays literal — `TestPlaceholderEscapeAndUnclosed`.
- [x] AC-7: unresolvable placeholders fail with `ErrUnresolvablePlaceholder` listing every location — `TestPlaceholderUnresolvedFails`.
- [x] AC-8: cycles fail with `ErrCircularPlaceholder` — `TestPlaceholderCircularReference`.
- [x] AC-9: `prefix` and `value` tags bind resolved values, including `int` and `[]string` fields, and literal sibling values are kept — `TestRunResolvesConfigurationPlaceholders`, `TestPlaceholderKeepsSiblingKeysOfResolvedValues`.

## Compatibility and risks

Breaking for configurations that contain literal `${...}` in values:
- Previously such text was passed through unchanged. Now it resolves when a matching path or environment variable exists, and fails startup otherwise.
- Migration: escape intended literals as `\${...}`, or provide the configuration path, environment variable or a `:default`.

Tag placeholders, expressions, binder and loader interfaces are unchanged.

## Test plan

- unit: `configure/placeholder_test.go` against the viper binder and raw loaders.
- integration: `TestRunResolvesConfigurationPlaceholders` through `ioc.RunTest`.
- negative: unresolvable and circular placeholders.

## Implementation notes

- `configure/placeholder.go`: brace-matching scanner (the tag regex cannot handle nested placeholders), recursion stack for cycle detection, sentinel errors.
- `configure/configure.go`: calls `resolvePlaceholders` after `loadConfigure`.
- Resolution happens in memory and each changed top-level subtree is written back whole with one `Binder.Set`. Setting nested leaf paths (v1.6.5, v1.6.6) put them in viper's override layer, which shadowed the sibling keys when a parent path was read: `prefix` binding lost every literal value next to a placeholder. Regression tests: `TestPlaceholderKeepsSiblingKeysOfResolvedValues`, `TestRunResolvesConfigurationPlaceholders` (`timeout`).
- Docs: README.md, README_zh.md, `skills/ioc-dev/references/config-injection.md`.
- No deviation from the contract.

## Close-out

- Tests: `go test -race ./...`, `go vet ./...` — PASS
