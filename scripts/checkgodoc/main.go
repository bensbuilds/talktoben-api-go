// Command checkgodoc fails when an internal package, or an exported
// declaration in one, has no doc comment.
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	problems, err := missingDocs("internal")
	if err != nil {
		fmt.Fprintf(os.Stderr, "checkgodoc: %v\n", err)
		os.Exit(1)
	}
	if len(problems) == 0 {
		return
	}
	for _, problem := range problems {
		fmt.Println(problem)
	}
	os.Exit(1)
}

func missingDocs(root string) ([]string, error) {
	var problems []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		found, err := missingDocsInDir(path)
		if err != nil {
			return err
		}
		problems = append(problems, found...)
		return nil
	})
	return problems, err
}

func missingDocsInDir(dir string) ([]string, error) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, skipTests, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, pkg := range pkgs {
		if !packageDocumented(pkg) {
			problems = append(problems, fmt.Sprintf("%s: package %s is missing a package comment", filepath.ToSlash(dir), pkg.Name))
		}
		for _, file := range pkg.Files {
			problems = append(problems, missingDocsInFile(fset, file)...)
		}
	}
	return problems, nil
}

func skipTests(info os.FileInfo) bool {
	name := info.Name()
	return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
}

func packageDocumented(pkg *ast.Package) bool {
	for _, file := range pkg.Files {
		if file.Doc != nil {
			return true
		}
	}
	return false
}

func missingDocsInFile(fset *token.FileSet, file *ast.File) []string {
	var problems []string
	ast.Inspect(file, func(node ast.Node) bool {
		switch decl := node.(type) {
		case *ast.FuncDecl:
			if decl.Name.IsExported() && decl.Doc == nil {
				problems = append(problems, formatMissing(fset, decl.Pos(), decl.Name.Name))
			}
			return false
		case *ast.GenDecl:
			if decl.Tok == token.IMPORT || decl.Doc != nil {
				return false
			}
			for _, spec := range decl.Specs {
				problems = append(problems, missingSpecDoc(fset, spec)...)
			}
			return false
		default:
			return true
		}
	})
	return problems
}

func missingSpecDoc(fset *token.FileSet, spec ast.Spec) []string {
	switch spec := spec.(type) {
	case *ast.TypeSpec:
		if spec.Name.IsExported() && spec.Doc == nil {
			return []string{formatMissing(fset, spec.Pos(), spec.Name.Name)}
		}
	case *ast.ValueSpec:
		if spec.Doc != nil {
			return nil
		}
		var problems []string
		for _, name := range spec.Names {
			if name.IsExported() {
				problems = append(problems, formatMissing(fset, name.Pos(), name.Name))
			}
		}
		return problems
	}
	return nil
}

func formatMissing(fset *token.FileSet, pos token.Pos, name string) string {
	position := fset.Position(pos)
	return fmt.Sprintf("%s:%d: %s", filepath.ToSlash(position.Filename), position.Line, name)
}
