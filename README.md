# go-kid/ioc

**English** | [中文](README_zh.md)

`go-kid/ioc` is a Go runtime dependency injection (IoC/DI) framework based on **tag + interface**.

## ✨ Features

- **Component Dependency Injection** (`wire` tag)
  - Inject by pointer type, interface type, or component name
  - Multiple implementation selection strategies (Primary/Qualifier)
  - Inject into interface slices/arrays
- **Configuration Injection** (`value` / `prop` / `prefix` tags)
  - Multiple configuration sources (command-line args, files, raw content)
  - Configuration placeholders `${...}`
  - Expression evaluation `#{...}` (arithmetic, logical, conditional, collection operations)
- **Lifecycle Management**: ApplicationRunner, CloserComponent, LazyInitComponent
- **`context.Context` lifecycle support**: WithContext variants for all lifecycle interfaces
- **Scope mechanism**: Singleton/Prototype
- **Conditional component registration**: Register components based on runtime conditions
- **Application event mechanism**: Publish and listen for application events
- **`log/slog` adapter support**: Integrate with Go's structured logging

## 📦 Installation

Requires **Go 1.21+**.

```bash
go get github.com/go-kid/ioc
```

## 🚀 Quick Start

```go
package main

import (
	"fmt"
	"github.com/go-kid/ioc"
)

// Component to be injected
type ComponentA struct {
	Name string
}

func (a *ComponentA) GetName() string {
	return a.Name
}

// Target struct that depends on ComponentA
type App struct {
	ComponentA *ComponentA `wire:""` // pointer + exported field + wire tag
}

func main() {
	a := new(App)

	// Register components
	ioc.Register(a)
	ioc.Register(&ComponentA{Name: "Comp-A"})

	// Run the framework
	_, err := ioc.Run()
	if err != nil {
		panic(err)
	}

	// Output: "Comp-A"
	fmt.Println(a.ComponentA.GetName())
}
```

> **Key points**: Dependency fields must be exported (start with uppercase) and use `wire:""` to declare injection.

## 📖 Documentation

### 1. Component Dependency Injection (`wire` tag)

Component injection is controlled via tag: `wire:"<name>,arg1=xxx,arg2=yyy"`

- `<name>`: optional, inject by component name
- `,arg=...`: optional extra arguments (e.g., `qualifier`)
- `wire:""` (empty) means inject by type

#### Inject by Pointer Type

```go
type Component struct {
	Name string
}

type App struct {
	C *Component `wire:""` // injected by *Component type
}
```

#### Inject by Interface Type

```go
type IComponent interface {
	GetName() string
}

type ComponentA struct{ Name string }
func (a *ComponentA) GetName() string { return a.Name }

type App struct {
	C IComponent `wire:""` // inject by interface type
}
```

#### Inject by Name

Implement `NamingComponent` interface to define component names:

```go
type ComponentA struct {
	Name          string
	componentName string
}

func (a *ComponentA) Naming() string { return a.componentName }

type App struct {
	ByName IComponent `wire:"comp-A"` // inject by component name
}
```

#### Multiple Implementation Selection Strategy

When an interface has multiple implementations, the container selects by priority:

1. Components implementing `WirePrimary` interface (primary)
2. Components without alias (not implementing `Naming()`)
3. One will be chosen (order not guaranteed)

**Using Primary marker:**

```go
type ComponentA struct {
	Name string
	definition.WirePrimaryComponent // embed Primary component
}
```

**Using Qualifier:**

```go
type ComponentA struct {
	qualifier string
}

func (a *ComponentA) Qualifier() string { return a.qualifier }

type App struct {
	C IComponent `wire:",qualifier=comp-A"` // use qualifier
}
```

#### Inject into Slice/Array

```go
type App struct {
	All []Interface `wire:""` // all Interface implementations
}
```

### 2. Configuration Injection

#### `prefix`: Bind Config Prefix

```go
type configA struct {
	B int   `yaml:"b"`
	C []int `yaml:"c"`
}

type App struct {
	A *configA `prefix:"a"` // bind config prefix "a"
}
```

Configuration (YAML):
```yaml
a:
  b: 123
  c: [1,2,3,4]
```

#### `value`: Literals / Placeholders / Expressions

```go
type T struct {
	DSN string `value:"${db.dsn}"`           // config placeholder
	Sum int    `value:"#{1+2}"`               // expression
	Str string `value:"foo"`                  // literal
}
```

#### `prop`: Sugar for `value`

```go
type DBConfig struct {
	DSN string `prop:"db.dsn"` // equivalent to value:"${db.dsn}"
}
```

#### Placeholders and Expressions

- **`${...}`**: Configuration placeholder, reads value from config
- **`#{...}`**: Expression evaluation, supports arithmetic, logical, conditional, collection operations

Example:

```go
type T struct {
	Arithmetic  int    `value:"#{1+(1*2)}"`                      // 3
	Comparison  bool   `value:"#{1/1==1}"`                       // true
	Conditional string `value:"#{1>2?'a':'b'}"`                  // "b"
	WithConfig  int    `value:"#{${number.val1}+${number.val2}}"` // use config
}
```

#### Placeholders in Configuration Values

After all loaders are merged, `${...}` inside configuration values is resolved, so one value can reference another:

```yaml
AppConfig:
  Env: dev
Runtime:
  stage: ${AppConfig.Env}                                    # "dev"
  publicFileURL: https://api.${AppConfig.Env}.example.com    # "https://api.dev.example.com"
  podEnv: ${POD_ENV:dev}                                     # env var POD_ENV, default "dev"
```

- `${name}` looks up the configuration path `name` (case-insensitive, full path) first, then the environment variable `name`; `${name:default}` falls back to `default`. Defaults and names may nest placeholders, e.g. `${a:${b}}`.
- Values merged from later loaders win, and references follow chains; circular references fail startup.
- A value that is exactly one placeholder keeps the referenced type (number, bool, list, map); otherwise the result is a string. `${Kafka.addr.0}` reads one list element.
- `\${` writes a literal `${`. A placeholder that resolves to nothing and has no default fails startup; the error lists every such placeholder.

### 3. Application Startup

**Style 1: Use `ioc.Run` / `ioc.Register`**

```go
ioc.Register(a)
ioc.Register(&ComponentA{Name: "Comp-A"})
_, err := ioc.Run()
```

**Style 2: Work with `app.App` Directly**

```go
application := app.NewApp()
err := application.Run(
	app.SetComponents(...),
	app.SetConfigLoader(loader.NewFileLoader("config.yaml")),
	app.SetConfigBinder(binder.NewViperBinder("yaml")),
)
```

### 4. Lifecycle Interfaces

- `ApplicationRunner`: executed after all components are refreshed
- `CloserComponent`: `Close()` called when app stops
- `LazyInitComponent`: marked as lazy initialization
- `PriorityComponent`: controls post-processor execution order
- `InitializeComponentWithContext` / `InitializingComponentWithContext`: context-aware Init/AfterPropertiesSet
- `ApplicationRunnerWithContext`: context-aware Run
- `CloserComponentWithContext`: context-aware Close
- `DestructionAwareComponentPostProcessor`: callback before created singletons are destroyed
- `ScopeComponent`: control component scope (singleton/prototype)
- `ConditionalComponent`: conditional registration based on runtime conditions
- `ApplicationEventListener` / `ApplicationEventPublisher`: event mechanism

### 5. Context Support

All lifecycle interfaces have WithContext variants. Components can implement them to receive a `context.Context` for timeout control, cancellation propagation, etc.

```go
// Run the framework with a context
app, err := ioc.RunWithContext(ctx)

// Set a shutdown timeout
_, err := ioc.Run(app.SetShutdownTimeout(30 * time.Second))
```

Context-aware lifecycle interfaces:

```go
// InitializeComponentWithContext (replaces InitializeComponent)
func (c *MyComp) Init(ctx context.Context) error { return nil }

// InitializingComponentWithContext (replaces InitializingComponent)
func (c *MyComp) AfterPropertiesSet(ctx context.Context) error { return nil }

// ApplicationRunnerWithContext (can coexist with ApplicationRunner)
func (r *MyRunner) RunWithContext(ctx context.Context) error { return nil }

// CloserComponentWithContext (can coexist with CloserComponent)
func (c *MyComp) CloseWithContext(ctx context.Context) error { return nil }
```

> **Note**: `Init(ctx)` and `AfterPropertiesSet(ctx)` have the same method names as their base interfaces but different signatures, so a component implements one or the other. `RunWithContext` and `CloseWithContext` use distinct method names, allowing a component to implement both the original and context-aware versions. Both lifecycle forms are discovered independently: implementing only the context-aware form is enough, and when both are present the context-aware method is called once.

### 6. Scope

Control component scope by implementing `ScopeComponent`:

- **Singleton** (default): single instance in the container
- **Prototype**: a new instance is shallow-copied from the registered template and fully populated on every access; it is not eagerly created

```go
import "github.com/go-kid/ioc/definition"

type MyPrototype struct{}

func (p *MyPrototype) Scope() string { return definition.ScopePrototype }
```

### 7. Conditional Registration

Implement `ConditionalComponent` to decide at runtime whether a component should be created:

```go
import "github.com/go-kid/ioc/definition"

type MyComp struct{}

func (c *MyComp) Condition(ctx definition.ConditionContext) bool {
	return ctx.HasComponent("dependency")
}
```

### 8. Events

Publish and listen for application events to enable loose coupling between components:

```go
import "github.com/go-kid/ioc/definition"

// Listen for events
type MyListener struct{}

func (l *MyListener) OnEvent(event definition.ApplicationEvent) error {
	// handle event
	return nil
}
```

Built-in events: `ComponentCreatedEvent` after a component is initialized, `ApplicationStartedEvent` after runners complete, and `ApplicationClosingEvent` before shutdown. On shutdown, destruction-aware post-processors run for created singletons in reverse creation order, then closer components are closed sequentially in reverse sorted order (higher `Order()` closes earlier; unordered closers are unspecified, implement `Ordered` for a deterministic order). Prototype instances are owned by their callers and are not destroyed automatically.

### 9. Extensions

Optional, opt-in packages live under `ext/`:

- `ext/effect` — reversible scoped cleanup (`Scope`: `Add` returns an idempotent disposer; cleanups run LIFO; embed `*effect.Scope` in a component and ioc closes it with the app).
- `ext/events` — typed `Event[T]`, `Waterfall[T]`, `Bail[T,R]` and `Serial[T,R]` dispatchers with disposers.
- `ext/assembly` — `Bundle` / `Profile` / patch layering and a factory `Build` that feeds `app.SetComponents`.

See [docs/sdd.md](docs/sdd.md) for the spec-first development process.

## 🏗️ Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                          app.App                                 │
│  ┌──────────────────┐              ┌──────────────────┐         │
│  │ Component Factory│              │    Configure     │         │
│  └────────┬─────────┘              └────────┬─────────┘         │
│           │                                  │                   │
│           │                                  │                   │
│  ┌────────▼─────────┐              ┌────────▼─────────┐       │
│  │ DefinitionRegistry│              │      Loader       │       │
│  │ SingletonRegistry│              │  (args/file/raw)  │       │
│  └────────┬─────────┘              └────────┬─────────┘       │
│           │                                  │                   │
│           │ register                         │                   │
│  ┌────────▼─────────┐              ┌────────▼─────────┐       │
│  │ComponentDefinition│              │      Binder       │       │
│  └────────┬─────────┘              │      (viper)       │       │
│           │                         └───────────────────┘       │
│           │ create                                               │
│  ┌────────▼─────────┐                                           │
│  │     Instance     │                                           │
│  └────────┬─────────┘                                           │
│           │                                                      │
│  ┌────────▼──────────────────────────────────────────┐          │
│  │            PostProcessors                          │          │
│  │  ┌────────────────────────────────────────────┐   │          │
│  │  │ • LoggerAware                               │   │          │
│  │  │ • ConfigQuoteAware ${...}                   │   │          │
│  │  │ • ExpressionTagAware #{...}                  │   │          │
│  │  │ • PropertiesAware prefix                    │   │          │
│  │  │ • ValueAware value/prop                     │   │          │
│  │  │ • DependencyAware wire                      │   │          │
│  │  │ • DependencyFunctionAware func               │   │          │
│  │  └────────────────────────────────────────────┘   │          │
│  └──────────────────────────────────────────────────┘          │
└─────────────────────────────────────────────────────────────────┘

Config Flow: Binder → ConfigQuoteAware, PropertiesAware, ValueAware, ExpressionTagAware
```

## 📚 Examples & Tests

- **Example projects**: `examples/debug_demo`, `examples/post_processor`
- **Post processor example**: `examples/post_processor/`
- **Performance tools**: `cmd/performance_analyst/`
- **Unit tests**: `unittest/component/builtin_inject/*`, `unittest/configure/*`

Run tests:

```bash
go test ./...
```

Pull requests and pushes to `main` also run the race detector, `go vet`, `go build`, and enforce at least 75% repository-wide statement coverage in GitHub Actions.

## 📄 License

[MIT License](./LICENSE)

## 🤝 Contributing

Contributions via Issues / PRs are welcome. Please ensure `go test ./...` passes before submitting.
