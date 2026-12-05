package livewire

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
)

// MakeCommand is make:livewire, which writes a new component: its Go type,
// its view, and its entry in the components package's All list.
type MakeCommand struct {
	config *Config
	inline bool
	test   bool
	force  bool
}

// Name returns make:livewire.
func (*MakeCommand) Name() string { return "make:livewire" }

// Aliases returns livewire:make, as Livewire's PHP command answers to both.
func (*MakeCommand) Aliases() []string { return []string{"livewire:make"} }

// Description describes the command.
func (*MakeCommand) Description() string { return "Create a new Livewire component" }

// Flags declares --inline, --test, and --force.
func (m *MakeCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&m.inline, "inline", false, "Create a component whose template lives in its Go file")
	flags.BoolVar(&m.test, "test", false, "Create a test for the component")
	flags.BoolVar(&m.force, "force", false, "Overwrite the component if it exists")
}

// Arguments declares the component's name.
func (*MakeCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{
		Name:        "NAME",
		Description: "The component's name, such as counter or posts.create",
		Required:    true,
	}}
}

// Run writes the component.
func (m *MakeCommand) Run(ctx context.Context, c *console.Console) error {
	base := config.From(ctx).App.BasePath
	dir := "components"
	viewPrefix := "livewire"
	if m.config != nil {
		dir = m.config.ComponentsDir
		viewPrefix = m.config.ViewPrefix
	}
	written, err := makeComponent(base, dir, viewPrefix, c.Args[0], m.inline, m.test, m.force)
	if err != nil {
		return err
	}
	for _, path := range written {
		c.Success("Created `" + path + "`.")
	}

	return nil
}

var componentNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*([._-][A-Za-z0-9]+)*$`)

// componentNames returns a component's registered name, Go type, file name,
// and view path from what the user typed: posts.create-form and
// Posts.CreateForm are posts.create-form, PostsCreateForm,
// posts_create_form.go, and posts/create-form.
func componentNames(input string) (name, typeName, file, viewPath string, err error) {
	input = strings.TrimSpace(strings.ReplaceAll(input, "/", "."))
	if !componentNamePattern.MatchString(input) {
		return "", "", "", "", fmt.Errorf("the component name `%s` must start with a letter and have only letters, digits, dots, dashes, and underscores", input)
	}
	var segments, words []string
	for _, segment := range strings.Split(input, ".") {
		segment = kebab(segment)
		segments = append(segments, segment)
		words = append(words, strings.FieldsFunc(segment, func(r rune) bool { return r == '-' })...)
	}
	for _, w := range words {
		typeName += strings.ToUpper(w[:1]) + w[1:]
	}
	file = strings.Join(words, "_")
	if strings.HasSuffix(file, "_test") {
		return "", "", "", "", fmt.Errorf("the component name `%s` can't end in `test`", input)
	}
	name = strings.Join(segments, ".")

	return name, typeName, file + ".go", strings.Join(segments, "/"), nil
}

// kebab converts CreateForm and create_form to create-form.
func kebab(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == '_' || r == '-':
			b.WriteByte('-')
		case r >= 'A' && r <= 'Z':
			if i > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteByte('-')
			}
			b.WriteRune(r + ('a' - 'A'))
		default:
			b.WriteRune(r)
		}
	}

	return b.String()
}

func makeComponent(base, dir, viewPrefix, input string, inline, test, force bool) ([]string, error) {
	name, typeName, file, viewPath, err := componentNames(input)
	if err != nil {
		return nil, err
	}
	pkg := filepath.Base(dir)
	componentsDir := filepath.Join(base, dir)
	display := func(parts ...string) string { return filepath.ToSlash(filepath.Join(parts...)) }

	goPath := filepath.Join(componentsDir, file)
	viewFile := filepath.Join(base, "resources", "views", filepath.FromSlash(strings.ReplaceAll(viewPrefix, ".", "/")), filepath.FromSlash(viewPath)+".html")
	if !force {
		if _, err := os.Stat(goPath); err == nil {
			return nil, fmt.Errorf("a component already exists at `%s`", display(dir, file))
		}
	}

	source, err := componentSource(pkg, typeName, name, inline)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(componentsDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(goPath, source, 0o644); err != nil {
		return nil, err
	}
	written := []string{display(dir, file)}

	if !inline {
		if err := os.MkdirAll(filepath.Dir(viewFile), 0o755); err != nil {
			return nil, err
		}
		rel, _ := filepath.Rel(base, viewFile)
		if err := writeNew(viewFile, []byte(viewStub), force); err != nil {
			return nil, fmt.Errorf("a view already exists at `%s`", filepath.ToSlash(rel))
		}
		written = append(written, filepath.ToSlash(rel))
	}

	if test {
		testPath := filepath.Join(componentsDir, strings.TrimSuffix(file, ".go")+"_test.go")
		if err := writeNew(testPath, testSource(pkg, typeName, name), force); err != nil {
			return nil, fmt.Errorf("a test already exists at `%s`", display(dir, filepath.Base(testPath)))
		}
		written = append(written, display(dir, filepath.Base(testPath)))
	}

	listPath := filepath.Join(componentsDir, "components.go")
	if err := addToAll(listPath, pkg, fmt.Sprintf("livewire.Define[%s](%q),", typeName, name)); err != nil {
		return nil, err
	}

	return written, nil
}

func writeNew(path string, data []byte, force bool) error {
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if !force {
		flags = os.O_WRONLY | os.O_CREATE | os.O_EXCL
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)

	return errors.Join(err, f.Close())
}

// addToAll adds entry to the All list in path, creating the file if it
// doesn't exist.
func addToAll(path, pkg, entry string) error {
	src, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		source := fmt.Sprintf(componentsFile, pkg, entry)
		formatted, err := format.Source([]byte(source))
		if err != nil {
			return err
		}

		return os.WriteFile(path, formatted, 0o644)
	}
	if err != nil {
		return err
	}
	if strings.Contains(string(src), entry) {
		return nil
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
	if err != nil {
		return fmt.Errorf("can't add the component to `%s`: %w", filepath.Base(path), err)
	}
	var list *ast.CompositeLit
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || list != nil {
			return true
		}
		for i, id := range spec.Names {
			if id.Name == "All" && i < len(spec.Values) {
				if lit, ok := spec.Values[i].(*ast.CompositeLit); ok {
					list = lit
				}
			}
		}

		return true
	})
	if list == nil {
		return fmt.Errorf("can't find the All list in `%s`; add %s to it yourself", filepath.Base(path), entry)
	}
	at := fset.Position(list.Rbrace).Offset
	updated := string(src[:at]) + "\t" + entry + "\n" + string(src[at:])
	formatted, err := format.Source([]byte(updated))
	if err != nil {
		return err
	}

	return os.WriteFile(path, formatted, 0o644)
}

const componentsFile = `// Package %[1]s holds the application's Livewire components.
package %[1]s

import livewire "github.com/reusserdesign/laravel-go-livewire"

// All lists the components, for livewire.Components in bootstrap/app.go.
var All = []livewire.Definition{
	%[2]s
}
`

const viewStub = `<div>
    {{/* Care about people's approval and you will be their prisoner. */}}
</div>
`

func componentSource(pkg, typeName, name string, inline bool) ([]byte, error) {
	var source string
	if inline {
		source = fmt.Sprintf(`package %s

import livewire "github.com/reusserdesign/laravel-go-livewire"

// %s is the %s component.
type %[2]s struct {
	livewire.Component
}

// Template renders the component.
func (c *%[2]s) Template() string {
	return `+"`"+`<div>
    {{/* Well done is better than well said. */}}
</div>`+"`"+`
}
`, pkg, typeName, name)
	} else {
		source = fmt.Sprintf(`package %s

import livewire "github.com/reusserdesign/laravel-go-livewire"

// %s is the %s component. It renders resources/views/livewire/%s.html.
type %[2]s struct {
	livewire.Component
}
`, pkg, typeName, name, strings.ReplaceAll(name, ".", "/"))
	}

	return format.Source([]byte(source))
}

func testSource(pkg, typeName, name string) []byte {
	source := fmt.Sprintf(`package %s_test

import (
	"testing"

	"github.com/reusserdesign/laravel-go-livewire/livewiretest"

	"app/tests"
)

func Test%sRenders(t *testing.T) {
	livewiretest.Test(t, tests.New(t), %q).AssertOK()
}
`, pkg, typeName, name)
	formatted, err := format.Source([]byte(source))
	if err != nil {
		return []byte(source)
	}

	return formatted
}
