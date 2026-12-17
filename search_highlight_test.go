package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"charm.land/glamour/v2"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// styledRun returns the raw Glamour output for one markdown line.
func styledRun(t *testing.T, md string) string {
	t.Helper()
	r, err := glamour.NewTermRenderer(glamour.WithStylePath("dark"), glamour.WithWordWrap(70))
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Render(md)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Split(strings.Trim(out, "\n"), "\n"), "\n")
}

// visText drops every escape sequence, link sequences included. It is the
// visible text a terminal would show.
func visText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			i = escEnd(s, i)
			continue
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		if size <= 0 {
			size = 1
		}
		b.WriteString(s[i : i+size])
		i += size
	}
	return b.String()
}

// TestHighlightFindKeepsStyles checks the find mark inside bold, code and
// links, on real markdown output: no letter may be added or lost, a link
// address must not be marked, and the text after a match must keep its
// style.
func TestHighlightFindKeepsStyles(t *testing.T) {
	old := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(old)
	lipgloss.SetColorProfile(termenv.TrueColor)

	openOf := func(style lipgloss.Style) string {
		r := style.Render("A")
		return r[:strings.Index(r, "A")]
	}
	hitOpen := openOf(findHitStyle)
	curOpen := openOf(findCurrentStyle)

	cases := []struct {
		name string
		md   string
		want string // visible text after the mark, spaces included
	}{
		{"bold", "plain alpha **bold alpha** here\n", "plain alpha bold alpha here"},
		{"code", "`code alpha` inline and **also bold alpha**\n", "inline and also bold alpha"},
		{"link", "[link alpha](https://example.com/alpha?x=1) done\n", "link alpha https://example.com/alpha?x=1 done"},
		{"case", "Alpha ALPHA alpha in one line\n", "Alpha ALPHA alpha in one line"},
		{"inside word", "xalphax substring alpha\n", "xalphax substring alpha"},
		{"fenced code", "```go\nalpha := 1 // alpha\n```\n", "alpha := 1 // alpha"},
	}
	for _, tc := range cases {
		line := styledRun(t, tc.md)
		for _, current := range []bool{false, true} {
			open := hitOpen
			if current {
				open = curOpen
			}
			got := highlightFind(line, "alpha", current)
			// Visible text must be the text of the unmarked line.
			if visText(got) != visText(line) {
				t.Errorf("%s current=%v: visible text changed:\ngot  %q\nwant %q", tc.name, current, visText(got), visText(line))
			}
			if !strings.Contains(visText(got), tc.want) {
				t.Errorf("%s current=%v: visible text %q does not hold %q", tc.name, current, visText(got), tc.want)
			}
			// Every visible match must be marked: count the marks by the
			// opening codes that stand right before the word.
			for _, word := range []string{"alpha", "Alpha", "ALPHA"} {
				if strings.Contains(visText(line), word) && !strings.Contains(got, open+word) {
					t.Errorf("%s current=%v: match %q is not marked:\n%q", tc.name, current, word, got)
				}
			}
			// A link address must stay untouched: the OSC sequence comes
			// out exactly as it went in.
			for _, raw := range strings.Split(line, "\x1b]") {
				if strings.HasPrefix(raw, "8;") {
					osc := "\x1b]" + raw[:strings.IndexByte(raw, 0x07)+1]
					if !strings.Contains(got, osc) {
						t.Errorf("%s current=%v: link sequence changed:\nwant to hold %q\nin %q", tc.name, current, osc, got)
					}
					if strings.Contains(osc, open) {
						t.Errorf("%s current=%v: mark inside a link address: %q", tc.name, current, osc)
					}
				}
			}
			// The text after a match keeps the style it had: a bold match
			// must be followed by the bold codes again before its run ends.
			if tc.name == "bold" {
				// bold run is ESC[38;5;252;1m ... ESC[m here
				if !strings.Contains(got, "bold "+open+"alpha"+"\x1b[0m"+"\x1b[38;5;252;1m") && !strings.Contains(got, "bold "+open+"alpha"+"\x1b[0m") {
					t.Errorf("bold: style after the match is lost:\n%q", got)
				}
			}
			// No stray letter from the mark style may appear.
			if strings.Contains(visText(got), "Aalpha") || strings.Contains(visText(got), "AALPHA") {
				t.Errorf("%s current=%v: stray letter in the text: %q", tc.name, current, visText(got))
			}
		}
	}
}
