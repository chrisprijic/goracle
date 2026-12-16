package oraclelint

import (
	"go/ast"
	"regexp"
	"strings"
)

// lawBlockRule: a file that declares a goracle.Property opens with its law
// block, the comment that says what the oracle owns, shows its contract,
// and states its laws. The law block is the package doc comment, or else
// the first comment before the first declaration; directives such as
// //go:build are not comments here. A contract is a code block of the law
// block, fenced with ``` or indented as in a Go doc comment, that has an
// arrow line: code, then a comment that starts with →. Each line of a
// contract is the public API as a caller writes it, so its code may not
// call an assertion or test helper.
var lawBlockRule = &rule{
	name:  "law-block",
	scope: oracleFile,
	messages: map[string]string{
		"missingLawBlock":   "This oracle file has no law block. Open it with a comment that says what the oracle owns, shows its contract as `call // → result` lines in a code block, and states its laws: agents read it before they change the oracle or the code it owns.",
		"missingContract":   "The law block has no contract. Add a code block of `call // → result` lines that call the public API, right after the sentences on what the oracle owns.",
		"contractNotPublic": "This contract line calls `%s`, a test helper or assertion. A contract line is the public API call as a caller writes it, then `// →` and the result the caller sees.",
	},
	check: checkLawBlock,
}

// contractHelpers are the assertions and test helpers a contract line may
// not use. Each pattern's last group is the name the report gives.
var contractHelpers = []*regexp.Regexp{
	regexp.MustCompile(`(?:^|[^\p{L}\p{N}_.])((?:t|tb|b|f)\.(?:Error|Errorf|Fatal|Fatalf|Fail|FailNow|Skip|Skipf|Log|Logf))\s*\(`),
	regexp.MustCompile(`(?:^|[^\p{L}\p{N}_.])(assert|require)\s*[.(]`),
	regexp.MustCompile(`(?:^|[^\p{L}\p{N}_.])(observe)\s*\(`),
	regexp.MustCompile(`\.(RunOne)\s*\(`),
	regexp.MustCompile(`(?:^|[^\p{L}\p{N}_.])(reflect\.DeepEqual|cmp\.Diff|cmp\.Equal|` + regexp.QuoteMeta(frameworkOf().name) + `\.\p{L}[\p{L}\p{N}_]*)\s*[(\[{]`),
}

func checkLawBlock(p *pass) {
	if !p.declaresProperty(p.file) || len(p.file.AST.Decls) == 0 {
		return
	}
	block := lawBlock(p.file.AST)
	if block == nil {
		p.reportAt(1, "missingLawBlock")
		return
	}
	var contracts [][]commentLine
	for _, code := range codeBlocks(p, block) {
		for _, line := range code {
			if _, comment, ok := splitLine(line.text); ok && strings.HasPrefix(strings.TrimSpace(comment), "→") {
				contracts = append(contracts, code)
				break
			}
		}
	}
	if len(contracts) == 0 {
		p.report(block.Pos(), "missingContract")
	}
	for _, code := range contracts {
		for _, line := range code {
			if name := contractHelper(line.text); name != "" {
				p.reportAt(line.line, "contractNotPublic", name)
			}
		}
	}
}

// lawBlock is the package doc comment, or else the first comment group
// before the first declaration that is more than directives.
func lawBlock(f *ast.File) *ast.CommentGroup {
	if f.Doc != nil && strings.TrimSpace(f.Doc.Text()) != "" {
		return f.Doc
	}
	for _, g := range f.Comments {
		if g.End() > f.Decls[0].Pos() {
			break
		}
		if strings.TrimSpace(g.Text()) != "" {
			return g
		}
	}
	return nil
}

type commentLine struct {
	text string
	line int
}

// codeBlocks are the law block's fenced blocks, and in // comments its
// runs of indented lines. A fence that is never closed runs to the end.
func codeBlocks(p *pass, g *ast.CommentGroup) [][]commentLine {
	var blocks [][]commentLine
	var fence, indented []commentLine
	inFence := false
	flush := func() {
		if len(indented) > 0 {
			blocks = append(blocks, indented)
			indented = nil
		}
	}
	for _, c := range g.List {
		first := p.fset.Position(c.Pos()).Line
		slash := strings.HasPrefix(c.Text, "//")
		var raw []string
		if slash {
			raw = []string{strings.TrimPrefix(c.Text[2:], " ")}
		} else {
			raw = strings.Split(strings.TrimSuffix(strings.TrimPrefix(c.Text, "/*"), "*/"), "\n")
		}
		for i, text := range raw {
			if !slash {
				text = blockStar.ReplaceAllString(text, "")
			}
			line := commentLine{text: text, line: first + i}
			switch {
			case strings.HasPrefix(strings.TrimSpace(text), "```"):
				flush()
				if inFence {
					blocks = append(blocks, fence)
					fence = nil
				}
				inFence = !inFence
			case inFence:
				fence = append(fence, line)
			case slash && (strings.HasPrefix(text, "\t") || strings.HasPrefix(text, " ")):
				indented = append(indented, line)
			case slash && strings.TrimSpace(text) == "" && len(indented) > 0:
			default:
				flush()
			}
		}
	}
	flush()
	if inFence {
		blocks = append(blocks, fence)
	}
	return blocks
}

var blockStar = regexp.MustCompile(`^\s*\*\s?`)

// splitLine splits a line of Go at its first // outside a string, rune,
// or raw string literal: the code before it, with each literal's text
// left out, and the comment after it.
func splitLine(text string) (code, comment string, ok bool) {
	var b strings.Builder
	var quote byte
	for i := 0; i < len(text); i++ {
		ch := text[i]
		switch {
		case quote != 0:
			if ch == '\\' && quote != '`' {
				i++
			} else if ch == quote {
				quote = 0
				b.WriteByte(ch)
			}
		case ch == '/' && i+1 < len(text) && text[i+1] == '/':
			return b.String(), text[i+2:], true
		default:
			if ch == '"' || ch == '\'' || ch == '`' {
				quote = ch
			}
			b.WriteByte(ch)
		}
	}
	return b.String(), "", false
}

// contractHelper is the first assertion or test helper that a contract
// line's code uses, or "".
func contractHelper(text string) string {
	code, _, _ := splitLine(text)
	for _, pattern := range contractHelpers {
		if m := pattern.FindStringSubmatch(code); m != nil {
			return m[len(m)-1]
		}
	}
	return ""
}
