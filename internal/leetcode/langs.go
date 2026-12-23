package leetcode

// Lang is a language LeetCode judges.
type Lang struct {
	Slug    string // LeetCode's langSlug
	Name    string
	Ext     string // file extension
	Comment string // line comment prefix
}

// Langs are the languages leet knows file extensions for.
var Langs = []Lang{
	{"python3", "Python 3", "py", "#"},
	{"python", "Python 2", "py2.py", "#"},
	{"cpp", "C++", "cpp", "//"},
	{"java", "Java", "java", "//"},
	{"c", "C", "c", "//"},
	{"csharp", "C#", "cs", "//"},
	{"javascript", "JavaScript", "js", "//"},
	{"typescript", "TypeScript", "ts", "//"},
	{"golang", "Go", "go", "//"},
	{"rust", "Rust", "rs", "//"},
	{"kotlin", "Kotlin", "kt", "//"},
	{"swift", "Swift", "swift", "//"},
	{"ruby", "Ruby", "rb", "#"},
	{"php", "PHP", "php", "//"},
	{"dart", "Dart", "dart", "//"},
	{"scala", "Scala", "scala", "//"},
	{"elixir", "Elixir", "ex", "#"},
	{"erlang", "Erlang", "erl", "%"},
	{"racket", "Racket", "rkt", ";"},
	{"mysql", "MySQL", "sql", "--"},
	{"mssql", "MS SQL Server", "mssql.sql", "--"},
	{"oraclesql", "Oracle", "oracle.sql", "--"},
	{"postgresql", "PostgreSQL", "pg.sql", "--"},
	{"pythondata", "Pandas", "pandas.py", "#"},
	{"bash", "Bash", "sh", "#"},
}

// LangBySlug finds a language; unknown slugs get a .txt file.
func LangBySlug(slug string) Lang {
	for _, l := range Langs {
		if l.Slug == slug {
			return l
		}
	}
	return Lang{Slug: slug, Name: slug, Ext: slug + ".txt", Comment: "#"}
}
