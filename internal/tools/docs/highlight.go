package docs

import (
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// highlightLang colours a code block of a language other than Heron with
// Chroma's lexer for it, as spans of the tk-* classes Heron's own
// highlighter writes, so every block takes its colours from the theme's
// syntax tokens. ok is false where no lexer knows the language.
func highlightLang(lang, code string) (string, bool) {
	l := lexerFor(lang)
	if l == nil {
		return "", false
	}
	it, err := chroma.Coalesce(l).Tokenise(nil, code)
	if err != nil {
		return "", false
	}
	toks := it.Tokens()
	// Chroma ends the last line with a newline the block may not have.
	if n := len(toks); n > 0 && !strings.HasSuffix(code, "\n") {
		toks[n-1].Value = strings.TrimSuffix(toks[n-1].Value, "\n")
	}
	var b strings.Builder
	for _, t := range toks {
		if t.Value == "" {
			continue
		}
		if cls := tokenClassOf(t.Type); cls != "" {
			b.WriteString(`<span class="` + cls + `">` + esc(t.Value) + `</span>`)
		} else {
			b.WriteString(esc(t.Value))
		}
	}
	return b.String(), true
}

// lexerFor finds the lexer of a code block's language by name, alias or
// file extension; plain text has none.
func lexerFor(lang string) chroma.Lexer {
	lang = strings.ToLower(strings.TrimSpace(lang))
	switch lang {
	case "", "text", "txt", "plain", "plaintext":
		return nil
	case "cddl":
		return cddlLexer()
	}
	if l := lexers.Get(lang); l != nil && l != lexers.Fallback {
		return l
	}
	return nil
}

// tokenClassOf maps a Chroma token type onto Heron's token classes.
func tokenClassOf(t chroma.TokenType) string {
	switch {
	case t == chroma.KeywordType, t == chroma.NameBuiltin, t == chroma.NameClass:
		return "tk-type"
	case t.InCategory(chroma.Keyword), t == chroma.OperatorWord, t == chroma.GenericHeading, t == chroma.GenericSubheading:
		return "tk-kw"
	case t == chroma.NameDecorator:
		return "tk-ann"
	case t == chroma.NameTag, t == chroma.NameAttribute, t == chroma.NameFunction, t == chroma.NameVariable:
		return "tk-name"
	case t.InCategory(chroma.Comment):
		return "tk-comment"
	case t.InSubCategory(chroma.LiteralString), t == chroma.GenericInserted:
		return "tk-str"
	case t.InSubCategory(chroma.LiteralNumber):
		return "tk-num"
	case t == chroma.Operator, t == chroma.Punctuation, t == chroma.GenericPrompt:
		return "tk-punct"
	}
	return ""
}

// cddlLexer is a lexer for CDDL (RFC 8610), which Chroma doesn't ship:
// comments, strings, numbers, the prelude's types, control operators,
// occurrence indicators and tags.
var cddlLexer = sync.OnceValue(func() chroma.Lexer {
	return chroma.MustNewLexer(&chroma.Config{Name: "CDDL", Aliases: []string{"cddl"}, Filenames: []string{"*.cddl"}}, func() chroma.Rules {
		return chroma.Rules{
			"root": {
				{Pattern: `;[^\n]*`, Type: chroma.CommentSingle},
				{Pattern: `\s+`, Type: chroma.TextWhitespace},
				{Pattern: `"(\\.|[^"\\])*"`, Type: chroma.LiteralString},
				{Pattern: `'(\\.|[^'\\])*'`, Type: chroma.LiteralString},
				{Pattern: `h'[0-9a-fA-F\s]*'|b64'[^']*'`, Type: chroma.LiteralString},
				{Pattern: `#\d+(\.\d+)?`, Type: chroma.NameDecorator},
				{Pattern: `#\d?`, Type: chroma.NameDecorator},
				{Pattern: `-?0x[0-9a-fA-F]+|-?\d+(\.\d+)?([eE][+-]?\d+)?`, Type: chroma.LiteralNumber},
				{Pattern: `\.[a-z][a-z0-9-]*`, Type: chroma.Keyword},
				{Pattern: `\b(any|uint|nint|int|bstr|bytes|tstr|text|tdate|time|number|biguint|bignint|bigint|integer|unsigned|decfrac|bigfloat|eb64url|eb64legacy|eb16|encoded-cbor|uri|b64url|b64legacy|regexp|mime-message|cbor-any|float16|float32|float64|float16-32|float32-64|float|false|true|bool|nil|null|undefined)\b`, Type: chroma.KeywordType},
				{Pattern: `[A-Za-z@_$][A-Za-z0-9@_$.-]*[A-Za-z0-9@_$]|[A-Za-z@_$]`, Type: chroma.NameVariable},
				{Pattern: `=>|//|/=|//=|\.\.\.?|[=:?*+~&^/]`, Type: chroma.Operator},
				{Pattern: `[{}()\[\]<>,]`, Type: chroma.Punctuation},
				{Pattern: `.`, Type: chroma.Text},
			},
		}
	})
})
