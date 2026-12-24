package editor

// langSpec is what the editor knows about a language: how it indents,
// comments and quotes, and which chroma lexer colours it.
type langSpec struct {
	lexer  string // chroma lexer name
	indent string // one level when the file does not show its own

	line   []string    // line comment prefixes; the first is what ctrl+/ adds
	block  [][2]string // block comments that may span lines
	multi  []string    // string delimiters that may span lines (""" ''' `)
	quotes string      // quote characters of one-line strings

	colon    bool // a line ending in ':' opens a block (Python)
	noSingle bool // ' is not a string quote (Rust lifetimes, Lisp)
}

var (
	cLike = langSpec{indent: "    ", line: []string{"//"}, block: [][2]string{{"/*", "*/"}}, quotes: `"'`}

	langs = map[string]langSpec{
		"python3":    {lexer: "python", indent: "    ", line: []string{"#"}, multi: []string{`"""`, `'''`}, quotes: `"'`, colon: true},
		"python":     {lexer: "python2", indent: "    ", line: []string{"#"}, multi: []string{`"""`, `'''`}, quotes: `"'`, colon: true},
		"pythondata": {lexer: "python", indent: "    ", line: []string{"#"}, multi: []string{`"""`, `'''`}, quotes: `"'`, colon: true},
		"cpp":        with(cLike, "c++"),
		"c":          with(cLike, "c"),
		"java":       with(cLike, "java"),
		"csharp":     with(cLike, "c#"),
		"javascript": withMulti(with(cLike, "javascript"), "`"),
		"typescript": withMulti(with(cLike, "typescript"), "`"),
		"golang":     {lexer: "go", indent: "\t", line: []string{"//"}, block: [][2]string{{"/*", "*/"}}, multi: []string{"`"}, quotes: `"'`},
		"rust":       {lexer: "rust", indent: "    ", line: []string{"//"}, block: [][2]string{{"/*", "*/"}}, quotes: `"`, noSingle: true},
		"kotlin":     withMulti(with(cLike, "kotlin"), `"""`),
		"swift":      withMulti(with(cLike, "swift"), `"""`),
		"scala":      withMulti(with(cLike, "scala"), `"""`),
		"dart":       withMulti(with(langSpec{indent: "  ", line: []string{"//"}, block: [][2]string{{"/*", "*/"}}, quotes: `"'`}, "dart"), `"""`, `'''`),
		"php":        {lexer: "php", indent: "    ", line: []string{"//", "#"}, block: [][2]string{{"/*", "*/"}}, quotes: `"'`},
		"ruby":       {lexer: "ruby", indent: "  ", line: []string{"#"}, quotes: `"'`},
		"elixir":     {lexer: "elixir", indent: "  ", line: []string{"#"}, multi: []string{`"""`}, quotes: `"'`},
		"erlang":     {lexer: "erlang", indent: "    ", line: []string{"%"}, quotes: `"`, noSingle: true},
		"racket":     {lexer: "racket", indent: "  ", line: []string{";"}, block: [][2]string{{"#|", "|#"}}, quotes: `"`, noSingle: true},
		"mysql":      {lexer: "mysql", indent: "    ", line: []string{"--"}, block: [][2]string{{"/*", "*/"}}, quotes: `"'`},
		"mssql":      {lexer: "sql", indent: "    ", line: []string{"--"}, block: [][2]string{{"/*", "*/"}}, quotes: `"'`},
		"oraclesql":  {lexer: "sql", indent: "    ", line: []string{"--"}, block: [][2]string{{"/*", "*/"}}, quotes: `"'`},
		"postgresql": {lexer: "sql", indent: "    ", line: []string{"--"}, block: [][2]string{{"/*", "*/"}}, quotes: `"'`},
		"bash":       {lexer: "bash", indent: "    ", line: []string{"#"}, quotes: `"'`},
	}
)

func with(s langSpec, lexer string) langSpec { s.lexer = lexer; return s }

func withMulti(s langSpec, delims ...string) langSpec {
	s.multi = append(append([]string(nil), s.multi...), delims...)
	return s
}

// specFor is the language's spec; unknown languages get plain text with
// # comments.
func specFor(slug string) langSpec {
	if s, ok := langs[slug]; ok {
		return s
	}
	return langSpec{indent: "    ", line: []string{"#"}, quotes: `"'`}
}

// commentPrefix is what ctrl+/ puts in front of a line.
func (s langSpec) commentPrefix() string {
	if len(s.line) > 0 {
		return s.line[0]
	}
	return "#"
}

var pairs = map[rune]rune{'(': ')', '[': ']', '{': '}', '"': '"', '\'': '\''}

func isOpener(r rune) bool { return r == '(' || r == '[' || r == '{' }
func isCloser(r rune) bool { return r == ')' || r == ']' || r == '}' }

func opener(c rune) rune {
	switch c {
	case ')':
		return '('
	case ']':
		return '['
	case '}':
		return '{'
	}
	return 0
}

// detectIndent is the file's own indent unit when it shows one: a tab if
// lines start with tabs, else the most common step between indents of
// lines in a row (2 or 4 spaces). def is used otherwise.
func detectIndent(lines [][]rune, def string) string {
	tabs, spaces := 0, 0
	steps := map[int]int{}
	prev := 0
	for _, l := range lines {
		if len(l) == 0 || allSpace(l) {
			continue
		}
		switch l[0] {
		case '\t':
			tabs++
			continue
		case ' ':
			spaces++
		}
		n := 0
		for n < len(l) && l[n] == ' ' {
			n++
		}
		if d := n - prev; d >= 2 && d <= 8 {
			steps[d]++
		}
		prev = n
	}
	if tabs > spaces {
		return "\t"
	}
	best, bestN := 0, 0
	for d, c := range steps {
		if c > bestN || (c == bestN && d < best) {
			best, bestN = d, c
		}
	}
	if best == 0 || def == "\t" && spaces == 0 {
		return def
	}
	b := make([]byte, best)
	for i := range b {
		b[i] = ' '
	}
	return string(b)
}

func allSpace(l []rune) bool {
	for _, r := range l {
		if r != ' ' && r != '\t' {
			return false
		}
	}
	return true
}
