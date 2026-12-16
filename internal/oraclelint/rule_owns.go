package oraclelint

import (
	"go/ast"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ownsRule: every goracle.Property names the production code it answers
// for in Owns, in the forms that ownership.Validate accepts: file.go, or
// file.go#Unit where a unit is a function, Type.Method, or a package
// variable or constant of that file. The file is a production file of the
// package directory that the active build includes. The list is read
// as elements reads it. A list with a part the rule cannot read may carry
// entries unseen, so it is not reported as missing or empty.
var ownsRule = &rule{
	name:  "owns",
	scope: oracleFile,
	messages: map[string]string{
		"missingOwns":  "This goracle.Property has no Owns list. Name the production code it answers for, as `Owns: []string{\"file.go#Func\"}`. Without it the gap check judges none of that code.",
		"emptyOwns":    "This Owns list is empty. Name the production code this property answers for, as `file.go`, `file.go#Func`, `file.go#Type.Method`, or `file.go#variable`. The gap check judges none of that code.",
		"unknownOwner": "`%s` %s, so the gap check refuses it. Name a production file of this package as `file.go`, `file.go#Func`, `file.go#Type.Method`, or `file.go#variable`.",
	},
	check: checkOwns,
}

var ownerForm = regexp.MustCompile(`^([^/\\#]+\.go)(?:#([\p{L}_][\p{L}\p{N}_]*(?:\.[\p{L}_][\p{L}\p{N}_]*)?))?$`)

func checkOwns(p *pass) {
	p.properties(func(lit *ast.CompositeLit) {
		if len(lit.Elts) > 0 {
			if _, isKeyed := lit.Elts[0].(*ast.KeyValueExpr); !isKeyed {
				return
			}
		}
		kv := keyed(lit, "Owns")
		if kv == nil {
			p.report(lit.Pos(), "missingOwns")
			return
		}
		elems, opaque := p.elements(p.file, kv.Value)
		if len(elems) == 0 && !opaque {
			p.report(kv.Value.Pos(), "emptyOwns")
		}
		for _, e := range elems {
			text, ok := stringValue(e.file, e.expr)
			if !ok {
				continue
			}
			if problem := p.owner(text); problem != "" {
				p.report(p.at(e, kv.Value).Pos(), "unknownOwner", text, problem)
			}
		}
	})
}

// owner says what is wrong with an Owns entry, or "" when it names a
// production file of the package directory and a unit it declares.
func (p *pass) owner(entry string) string {
	m := ownerForm.FindStringSubmatch(entry)
	if m == nil {
		return "is not of the form file.go or file.go#Unit"
	}
	if strings.HasSuffix(m[1], "_test.go") {
		return "names a test file, which the gap check never mutates"
	}
	pkgs, _ := p.packages(p.file.Pkg.Dir)
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			if filepath.Base(f.Path) != m[1] {
				continue
			}
			if built := p.built(p.file.Pkg.Dir); built != nil && !built[m[1]] {
				return "names a file that this build excludes"
			}
			if m[2] == "" || declares(f.AST, m[2]) {
				return ""
			}
			return "names no unit that " + m[1] + " declares"
		}
	}
	return "names no Go source file in this directory"
}

// built is the set of files that go list puts in the package in dir,
// under the active GOOS, GOARCH and build tags, as the gap check reads
// them. It is nil when go list fails, so no entry is refused for its build.
func (l *loader) built(dir string) map[string]bool {
	if files, ok := l.builds[dir]; ok {
		return files
	}
	var files map[string]bool
	cmd := exec.Command("go", "list", "-e", "-f", `{{join .GoFiles "\n"}}{{"\n"}}{{join .CgoFiles "\n"}}`, ".")
	cmd.Dir = dir
	if out, err := cmd.Output(); err == nil {
		files = map[string]bool{}
		for _, name := range strings.Split(string(out), "\n") {
			files[name] = true
		}
	}
	l.builds[dir] = files
	return files
}

// declares reports whether a file declares the unit symbol, named as the
// gap check names it: Func, Type.Method, or a package variable or
// constant. A type is not a unit, and neither is the blank name.
func declares(f *ast.File, symbol string) bool {
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) > 0 {
				name = receiverName(d.Recv.List[0].Type) + "." + name
			}
			if name == symbol {
				return true
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				if s, ok := spec.(*ast.ValueSpec); ok && symbol != "_" &&
					slices.ContainsFunc(s.Names, func(id *ast.Ident) bool { return id.Name == symbol }) {
					return true
				}
			}
		}
	}
	return false
}
