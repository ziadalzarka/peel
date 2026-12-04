package tui

import (
	"strings"

	"github.com/alecthomas/chroma/v2"
)

const markdownAddedMark = "│"

var markdownExtensions = map[string]bool{
	".md":       true,
	".markdown": true,
	".mkd":      true,
	".mdown":    true,
}

func isMarkdown(path string) bool {
	return markdownExtensions[strings.ToLower(extensionOf(path))]
}

var markdownLexer = chroma.Coalesce(chroma.MustNewLexer(
	&chroma.Config{Name: "peel markdown"},
	func() chroma.Rules {
		return chroma.Rules{
			"root": {
				{Pattern: `^( {0,3}#{1,6})([ \t].*)?$`, Type: chroma.ByGroups(
					chroma.Punctuation, chroma.GenericHeading,
				)},
				{Pattern: "^[ \t]*(?:`{3,}[^`]*|~{3,}.*)$", Type: chroma.Punctuation},
				{Pattern: `^[ \t]*\|?[ \t]*:?-{3,}:?[ \t]*(?:\|[ \t]*:?-{3,}:?[ \t]*)*\|?[ \t]*$`, Type: chroma.Punctuation},
				{Pattern: `\\.`, Type: chroma.Text},
				{Pattern: "(`+)[^`].*?(?<!`)\\1(?!`)", Type: chroma.LiteralStringBacktick},
				{Pattern: `(!?\[)([^\]]+)(\]\()([^)]*)(\))`, Type: chroma.ByGroups(
					chroma.Punctuation, chroma.GenericUnderline, chroma.Punctuation, chroma.NameAttribute, chroma.Punctuation,
				)},
				{Pattern: `<https?://[^>\s]+>|(?<![\w/])https?://[^\s<>()\[\]]+`, Type: chroma.GenericUnderline},
				{Pattern: `\*\*(?!\s)(?:[^*]|\*(?!\*))+?(?<!\s)\*\*`, Type: chroma.GenericStrong},
				{Pattern: `(?<!\w)__(?!\s)(?:[^_]|_(?!_))+?(?<!\s)__(?!\w)`, Type: chroma.GenericStrong},
				{Pattern: `\*(?![\s*])[^*]*?(?<![\s*])\*`, Type: chroma.GenericEmph},
				{Pattern: `(?<!\w)_(?![\s_])[^_]*?(?<![\s_])_(?!\w)`, Type: chroma.GenericEmph},
				{Pattern: `\|`, Type: chroma.Punctuation},
				{Pattern: `[│├┼┤─┌┬┐└┴┘]+`, Type: chroma.Operator},
				{Pattern: "[^\\\\`*_\\[!<|h│├┼┤─┌┬┐└┴┘]+", Type: chroma.Text},
				{Pattern: `.`, Type: chroma.Text},
			},
		}
	},
))

type markdownColours struct {
	accent, muted, rule string
}

var (
	darkMarkdown  = markdownColours{accent: "#79c0ff", muted: "#8b949e", rule: "#c9d1d9"}
	lightMarkdown = markdownColours{accent: "#0550ae", muted: "#59636e", rule: "#6e7781"}
)

func markdownStyle(base *chroma.Style, dark bool) (*chroma.Style, error) {
	c := lightMarkdown
	if dark {
		c = darkMarkdown
	}
	return base.Builder().
		Add(chroma.GenericHeading, "bold "+c.accent).
		Add(chroma.GenericStrong, "bold").
		Add(chroma.GenericEmph, "italic").
		Add(chroma.GenericUnderline, "underline "+c.accent).
		Add(chroma.NameAttribute, c.muted).
		Add(chroma.Punctuation, c.muted).
		Add(chroma.Operator, c.rule).
		Build()
}
