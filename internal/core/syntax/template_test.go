package syntax

import (
	"strings"
	"testing"
)

// A template file is structure whose inserts stand where names and values
// do, so the editor reads it as Heron: none of these is an error, and each
// stays lossless. The same text in a tree file is.
func TestTemplateFile(t *testing.T) {
	for _, c := range []struct{ src, shape string }{
		{"one: rule($author) {\n  must {{ do it }}\n}\n",
			"File(Declare(Path NamedType(Path Args(PositionalArg(PathExpr(Path(Insert(Path)))))) StructBody(TextNode(Path ProseBlock))))"},
		{"x(author = $author, implementer = ${who.name})\n",
			"File(Invoke(Path Args(NamedArg(PathExpr(Path(Insert(Path)))) NamedArg(PathExpr(Path(Insert(PathExpr(Path))))))))"},
		{"@http<get>(\"$path\")\nlist_${name}s(@query cursor?: String): op(Page(${name.pascal}))\n",
			"File(Declare(Annotation(Path Flags Args(PositionalArg(StringLit(Insert(Path))))) Path(Insert(PathExpr(Path))) Params(Param(Annotation(Path) NamedType(Path))) NamedType(Path Args(PositionalArg(CallExpr(PathExpr(Path) Args(PositionalArg(PathExpr(Path(Insert(PathExpr(Path))))))))))))"},
		{"get_$name(@path id: Int): op(${name.pascal})\n",
			"File(Declare(Path(Insert(Path)) Params(Param(Annotation(Path) NamedType(Path))) NamedType(Path Args(PositionalArg(PathExpr(Path(Insert(PathExpr(Path)))))))))"},
		{"${name}_count: Int\n$members\n", "File(Declare(Path(Insert(PathExpr(Path))) NamedType(Path)) Invoke(Path(Insert(Path))))"},
		{"| An [implementer](#$implementer) reads it.\n", "File(ProseLines(ProseLine(Insert(Path))))"},
	} {
		tr := Parse("kinds.macro.heron", c.src)
		if len(tr.Diags) != 0 {
			t.Errorf("%q: %v", c.src, tr.Diags)
		}
		if got := shape(tr.Root); got != c.shape {
			t.Errorf("%q\n got %s\nwant %s", c.src, got, c.shape)
		}
		if tr.Root.Text() != c.src {
			t.Errorf("%q: not lossless", c.src)
		}
	}
	if tr := Parse("kinds.heron", "one: rule($author)\n"); len(tr.Diags) == 0 {
		t.Error("an insert at a value's place parses in a tree file")
	}
}

// A template file's text, read as a template, is what a multi-line string
// holds: quotes are text, escapes and inserts are read.
func TestTemplateText(t *testing.T) {
	src := "a: rule($author) {\n  must {{ say \"\"\" and \\${x} }}\n}\n"
	n, diags := Template(src)
	if len(diags) != 0 {
		t.Fatal(diags)
	}
	var kinds []string
	for _, c := range n.Children {
		kinds = append(kinds, c.ElemKind().String())
	}
	if got := strings.Join(kinds, " "); got != "StringText Insert StringText Escape StringText" {
		t.Fatalf("parts %s", got)
	}
	if n.Text() != src {
		t.Fatal("not lossless")
	}
	if _, diags := Template("x ${y\n"); len(diags) == 0 {
		t.Fatal("an insert that doesn't close parses")
	}
}
