// Package livewire is a port of Laravel Livewire to Laravel for Go: full-stack
// components written as Go structs, rendered with the framework's views, and
// kept in sync with the browser by the official livewire.js client over
// Livewire's own wire protocol.
//
// A component is a struct that embeds [Component]. Its exported fields are its
// properties, its exported methods are its actions, and its view renders it:
//
//	type Counter struct {
//		livewire.Component
//		Count int `json:"count"`
//	}
//
//	func (c *Counter) Increment() { c.Count++ }
//
//	<!-- resources/views/livewire/counter.html -->
//	<div>
//		<h1>{{.Count}}</h1>
//		<button wire:click="increment">+</button>
//	</div>
//
// Register components when you install the package in bootstrap/app.go, then
// render them in any view with {{livewire "counter"}} or serve them as pages
// with [Page]:
//
//	Packages: []laravel.Package{
//		livewire.New(livewire.Components(
//			livewire.Define[components.Counter]("counter"),
//		)),
//	},
//
//	route.Get("/counter", livewire.Page("counter"))
package livewire

import (
	"context"
	"encoding/base64"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

// Livewire is the package. Install it with laravel.Options.Packages; handlers
// and template helpers reach it with [From].
type Livewire struct {
	configure []func(cfg *Config)

	config     Config
	key        []byte
	debug      bool
	testing    bool
	components map[string]Definition
	assetHash  string
	inline     templates
}

// New returns the package. Each configure function changes the settings read
// from the environment, such as registering components with [Components].
func New(configure ...func(cfg *Config)) *Livewire {
	return &Livewire{configure: configure}
}

// From returns the Livewire that ctx's application installed. It panics when
// the application didn't install the package.
func From(ctx context.Context) *Livewire {
	return laravel.ServicesOf[*Livewire](ctx)
}

// Config returns the package's settings.
func (lw *Livewire) Config() Config {
	return lw.config
}

// Register installs the package in an application: its settings, the update,
// script, and upload endpoints, the template helpers, the asset injection
// middleware, and the make:livewire command.
func (lw *Livewire) Register(app *laravel.Registrar) error {
	cfg := configFromEnv(app.Env())
	for _, change := range lw.configure {
		change(&cfg)
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	lw.config = cfg

	appCfg := app.Config()
	lw.key = appKey(appCfg.App.Key)
	lw.debug = appCfg.App.Debug
	lw.testing = appCfg.App.Env == config.Testing
	lw.assetHash = assetVersion()

	lw.components = make(map[string]Definition, len(cfg.Components))
	for _, def := range cfg.Components {
		if err := validName(def.Name); err != nil {
			return err
		}
		if def.New == nil {
			return fmt.Errorf("livewire: the component %q has no constructor", def.Name)
		}
		if _, ok := lw.components[def.Name]; ok {
			return fmt.Errorf("livewire: two components are named %q", def.Name)
		}
		lw.components[def.Name] = def
	}

	app.Services(lw)
	app.Views("livewire", packageViews())
	app.Bare(lw.assetRoutes)
	app.Web(lw.routes)
	app.ViewFuncs(lw.viewFuncs)
	app.Middleware(func(m *laravel.Middleware) {
		m.Web.Append(ShareRequest{})
		if cfg.InjectAssets {
			m.Web.Append(InjectAssets{})
		}
	})
	app.Commands(&MakeCommand{config: &lw.config})

	return nil
}

// Has reports whether a component is registered under name.
func (lw *Livewire) Has(name string) bool {
	_, ok := lw.components[name]

	return ok
}

// Names returns the registered component names in order.
func (lw *Livewire) Names() []string {
	return slices.Sorted(maps.Keys(lw.components))
}

// Definition registers a component under a name. Build one with [Define] or
// [DefineFunc]; packages such as Volt build their own.
type Definition struct {
	// Name is the component's name, such as "counter" or "posts.create",
	// which views, routes, and the browser use to find it.
	Name string
	// New returns a fresh component. Livewire calls it for every mount and
	// every update, so it must not share mutable state between calls.
	New func() Wired
}

// Wired is implemented by every component, through the [Component] it embeds.
type Wired interface {
	livewireComponent() *Component
}

// Define returns the definition of the component type T under name. Each
// instance starts as T's zero value; give properties their initial values in
// Mount, or use [DefineFunc].
func Define[T any, P interface {
	*T
	Wired
}](name string) Definition {
	return Definition{Name: name, New: func() Wired { return P(new(T)) }}
}

// DefineFunc returns the definition of a component that newComponent builds,
// such as one whose properties start with values other than zero.
func DefineFunc[P Wired](name string, newComponent func() P) Definition {
	return Definition{Name: name, New: func() Wired { return newComponent() }}
}

// Components returns a configure function that registers components, for
// [New]:
//
//	livewire.New(livewire.Components(components.All...))
func Components(defs ...Definition) func(cfg *Config) {
	return func(cfg *Config) {
		cfg.Components = append(cfg.Components, defs...)
	}
}

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*(\.[a-z0-9][a-z0-9_-]*)*$`)

func validName(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("livewire: the component name %q must be lowercase words separated by dots or dashes, such as \"posts.create-form\"", name)
	}

	return nil
}

// appKey returns the raw bytes of APP_KEY, which sign snapshots as Laravel's
// encrypter key signs them in PHP.
func appKey(key string) []byte {
	if encoded, ok := strings.CutPrefix(key, "base64:"); ok {
		if raw, err := base64.StdEncoding.DecodeString(encoded); err == nil {
			return raw
		}
	}

	return []byte(key)
}

// definition returns the component registered under name.
func (lw *Livewire) definition(name string) (Definition, error) {
	def, ok := lw.components[name]
	if !ok {
		return Definition{}, &ComponentNotFoundError{Name: name}
	}

	return def, nil
}

// ComponentNotFoundError is returned when no component is registered under
// a name.
type ComponentNotFoundError struct {
	Name string
}

func (e *ComponentNotFoundError) Error() string {
	return fmt.Sprintf("livewire: unable to find component: [%s]", e.Name)
}

// typeName names a component's Go type for error messages.
func typeName(v any) string {
	return reflect.TypeOf(v).String()
}
