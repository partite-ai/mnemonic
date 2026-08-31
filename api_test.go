package mnemonic

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// The exported declarations of this package name the types an application
// reads and writes, and no type of the store. The store is the interface a
// storage provider implements, and the one place it appears is the store that
// New takes.
func TestTheAPINamesNoStoreType(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		// report fails for each store type that a node of one declaration
		// names.
		report := func(decl string, n ast.Node) {
			ast.Inspect(n, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == "store" {
					t.Errorf("%s: %s names store.%s", fset.Position(sel.Pos()), decl, sel.Sel.Name)
				}
				return true
			})
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if !d.Name.IsExported() || !exportedReceiver(d) {
					continue
				}
				if d.Recv == nil && d.Name.Name == "New" {
					// The store an application hands to the engine.
					report("New", d.Type.Results)
					continue
				}
				report(d.Name.Name, d.Type)
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						if s.Name.IsExported() {
							reportType(s, report)
						}
					case *ast.ValueSpec:
						for _, name := range s.Names {
							if name.IsExported() {
								report(name.Name, s)
							}
						}
					}
				}
			}
		}
	}
}

// exportedReceiver reports whether a function is a plain function or a method
// of an exported type.
func exportedReceiver(d *ast.FuncDecl) bool {
	if d.Recv == nil {
		return true
	}
	t := d.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	switch x := t.(type) {
	case *ast.Ident:
		return x.IsExported()
	case *ast.IndexExpr:
		return x.X.(*ast.Ident).IsExported()
	case *ast.IndexListExpr:
		return x.X.(*ast.Ident).IsExported()
	}
	return false
}

// reportType reports the store types that an exported type names where an
// application sees them: an alias, the exported fields of a struct, the
// methods of an interface, or the type itself.
func reportType(s *ast.TypeSpec, report func(string, ast.Node)) {
	switch t := s.Type.(type) {
	case *ast.StructType:
		for _, field := range t.Fields.List {
			exported := len(field.Names) == 0
			for _, name := range field.Names {
				exported = exported || name.IsExported()
			}
			if exported {
				report(s.Name.Name, field.Type)
			}
		}
	case *ast.InterfaceType:
		for _, m := range t.Methods.List {
			report(s.Name.Name, m.Type)
		}
	default:
		report(s.Name.Name, s.Type)
	}
}
