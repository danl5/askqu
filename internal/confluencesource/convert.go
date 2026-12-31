package confluencesource

import (
	"html"
	"regexp"
	"strings"

	xhtml "golang.org/x/net/html"
)

// StorageToMarkdown renders Confluence storage-format XHTML as markdown.
// It handles the common page vocabulary (headings, paragraphs, inline
// styles, links, lists, tables, images) plus the Confluence macro namespace
// (code/info/note/warning/tip/status/toc, ac:link, ac:image). Unknown
// elements are transparent — their children are still rendered — so content
// is never silently dropped.
func StorageToMarkdown(storage string) string {
	storage = preprocessStorage(storage)
	doc, err := xhtml.Parse(strings.NewReader(storage))
	if err != nil {
		return storage // unparseable: keep the raw storage rather than nothing
	}
	body := findBody(doc)
	if body == nil {
		return ""
	}
	var w strings.Builder
	renderBlocks(&w, childNodes(body), 0)
	out := w.String()
	// Collapse 3+ blank lines and trailing space; pages end with one newline.
	out = regexp.MustCompile(`\n{3,}`).ReplaceAllString(out, "\n\n")
	return strings.TrimSpace(out) + "\n"
}

// ponytail: two regex preprocesses stand in for a real XML tokenizer.
// (1) CDATA is unwrapped before parsing because x/net/html only honors CDATA
// inside SVG/MathML foreign content and would otherwise turn
// ac:plain-text-body code into a bogus comment; ceiling: code containing
// "]]>" breaks the match (Confluence cannot store that in one CDATA section
// either). (2) self-closing ac:/ri: tags get explicit close tags because the
// HTML parser ignores the trailing slash on non-void elements and would
// swallow following siblings into <ri:page> etc.; attribute values are
// XML-escaped by Confluence so [^>]* cannot over-match.
var cdataRe = regexp.MustCompile(`(?s)<!\[CDATA\[(.*?)\]\]>`)
var selfCloseRe = regexp.MustCompile(`<((?:ri|ac):[a-zA-Z-]+)((?:[^>"]|"[^"]*")*?)/>`)

func preprocessStorage(s string) string {
	s = cdataRe.ReplaceAllStringFunc(s, func(m string) string {
		inner := cdataRe.FindStringSubmatch(m)[1]
		return html.EscapeString(inner)
	})
	return selfCloseRe.ReplaceAllString(s, `<$1$2></$1>`)
}

func findBody(n *xhtml.Node) *xhtml.Node {
	if n.Type == xhtml.ElementNode && n.Data == "body" {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if b := findBody(c); b != nil {
			return b
		}
	}
	return nil
}

func childNodes(n *xhtml.Node) []*xhtml.Node {
	out := make([]*xhtml.Node, 0)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, c)
	}
	return out
}

func tag(n *xhtml.Node) string {
	return strings.ToLower(n.Data)
}

func attr(n *xhtml.Node, name string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val
		}
	}
	return ""
}

// macroParam reads <ac:parameter ac:name="key">value</ac:parameter>.
func macroParam(n *xhtml.Node, key string) string {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.ElementNode && tag(c) == "ac:parameter" && attr(c, "ac:name") == key {
			return strings.TrimSpace(textContent(c))
		}
	}
	return ""
}

// macroBodyText returns the text of <ac:plain-text-body> / rich-text body.
func macroBodyText(n *xhtml.Node, names ...string) string {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xhtml.ElementNode {
			continue
		}
		for _, name := range names {
			if tag(c) == name {
				return textContent(c)
			}
		}
	}
	return ""
}

func textContent(n *xhtml.Node) string {
	var w strings.Builder
	var walk func(*xhtml.Node)
	walk = func(cur *xhtml.Node) {
		if cur.Type == xhtml.TextNode {
			w.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return w.String()
}

func blank(w *strings.Builder) {
	s := w.String()
	if len(s) > 0 && !strings.HasSuffix(s, "\n\n") {
		if !strings.HasSuffix(s, "\n") {
			w.WriteString("\n")
		}
		w.WriteString("\n")
	}
}

func renderBlocks(w *strings.Builder, nodes []*xhtml.Node, depth int) {
	for _, n := range nodes {
		switch {
		case n.Type == xhtml.TextNode:
			if t := strings.TrimSpace(n.Data); t != "" {
				w.WriteString(t)
				blank(w)
			}
		case n.Type != xhtml.ElementNode:
			// comments / doctype: ignore
		default:
			renderBlock(w, n, depth)
		}
	}
}

func renderBlock(w *strings.Builder, n *xhtml.Node, depth int) {
	switch tag(n) {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		blank(w)
		level := int(tag(n)[1] - '0')
		w.WriteString(strings.Repeat("#", level) + " ")
		renderInline(w, childNodes(n))
		w.WriteString("\n")
		blank(w)
	case "p":
		blank(w)
		renderInline(w, childNodes(n))
		w.WriteString("\n")
		blank(w)
	case "br":
		w.WriteString("\n")
	case "hr":
		blank(w)
		w.WriteString("---\n")
		blank(w)
	case "blockquote":
		blank(w)
		var inner strings.Builder
		renderBlocks(&inner, childNodes(n), depth)
		for _, line := range strings.Split(strings.TrimRight(inner.String(), "\n"), "\n") {
			w.WriteString("> " + line + "\n")
		}
		blank(w)
	case "pre":
		blank(w)
		w.WriteString("```\n" + strings.TrimRight(textContent(n), "\n") + "\n```\n")
		blank(w)
	case "ul", "ol":
		renderList(w, n, depth)
		if depth == 0 {
			blank(w)
		}
	case "table":
		blank(w)
		renderTable(w, n)
		blank(w)
	case "ac:structured-macro":
		renderMacro(w, n, depth)
	case "ac:image":
		blank(w)
		renderImage(w, n)
		blank(w)
	case "ac:link":
		// A link sitting at block level: render it as its own paragraph.
		blank(w)
		renderInline(w, []*xhtml.Node{n})
		w.WriteString("\n")
		blank(w)
	case "script", "style", "ac:placeholder", "ac:inline-comment-marker":
		// no content value for search
	default:
		// div, span, section, unknown elements: transparent container.
		renderBlocks(w, childNodes(n), depth)
	}
}

func renderList(w *strings.Builder, list *xhtml.Node, depth int) {
	indent := strings.Repeat("  ", depth)
	num := 1
	for _, item := range childNodes(list) {
		if item.Type != xhtml.ElementNode || tag(item) != "li" {
			continue
		}
		bullet := "-"
		if tag(list) == "ol" {
			bullet = strings.Repeat(" ", 0) + intToStr(num) + "."
			num++
		}
		// Split the item's inline content from nested lists.
		inline := make([]*xhtml.Node, 0)
		nested := make([]*xhtml.Node, 0)
		for _, c := range childNodes(item) {
			if c.Type == xhtml.ElementNode && (tag(c) == "ul" || tag(c) == "ol") {
				nested = append(nested, c)
			} else {
				inline = append(inline, c)
			}
		}
		var line strings.Builder
		renderInline(&line, inline)
		w.WriteString(indent + bullet + " " + strings.TrimSpace(line.String()) + "\n")
		for _, nl := range nested {
			renderList(w, nl, depth+1)
		}
	}
}

func intToStr(i int) string {
	if i == 0 {
		return "0"
	}
	var digits [8]byte
	pos := len(digits)
	for i > 0 {
		pos--
		digits[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(digits[pos:])
}

func renderTable(w *strings.Builder, table *xhtml.Node) {
	rows := make([][]string, 0)
	header := false
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && tag(n) == "tr" {
			row := make([]string, 0)
			rowHeader := false
			for _, cell := range childNodes(n) {
				if cell.Type != xhtml.ElementNode || (tag(cell) != "td" && tag(cell) != "th") {
					continue
				}
				if tag(cell) == "th" {
					rowHeader = true
				}
				var cellText strings.Builder
				renderBlocks(&cellText, childNodes(cell), 0)
				t := strings.Join(strings.Fields(cellText.String()), " ")
				row = append(row, strings.ReplaceAll(t, "|", "\\|"))
			}
			if len(row) > 0 {
				if len(rows) == 0 && rowHeader {
					header = true
				}
				rows = append(rows, row)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(table)
	if len(rows) == 0 {
		return
	}
	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	emit := func(r []string) {
		w.WriteString("|")
		for i := 0; i < cols; i++ {
			cell := ""
			if i < len(r) {
				cell = r[i]
			}
			w.WriteString(" " + cell + " |")
		}
		w.WriteString("\n")
	}
	if !header {
		emit(make([]string, cols))
	}
	emit(rows[0])
	w.WriteString("|")
	for i := 0; i < cols; i++ {
		w.WriteString(" --- |")
	}
	w.WriteString("\n")
	for _, r := range rows[1:] {
		emit(r)
	}
}

func renderMacro(w *strings.Builder, n *xhtml.Node, depth int) {
	switch attr(n, "ac:name") {
	case "code":
		lang := macroParam(n, "language")
		body := macroBodyText(n, "ac:plain-text-body")
		blank(w)
		w.WriteString("```" + lang + "\n" + strings.TrimRight(body, "\n") + "\n```\n")
		blank(w)
	case "info", "note", "warning", "tip":
		title := macroParam(n, "title")
		blank(w)
		if title != "" {
			w.WriteString("> **" + title + "**\n")
		}
		var inner strings.Builder
		if body := findChild(n, "ac:rich-text-body"); body != nil {
			renderBlocks(&inner, childNodes(body), depth)
		}
		for _, line := range strings.Split(strings.TrimRight(inner.String(), "\n"), "\n") {
			if line != "" {
				w.WriteString("> " + line + "\n")
			}
		}
		blank(w)
	case "status":
		if t := macroParam(n, "title"); t != "" {
			w.WriteString("`" + t + "`\n")
		}
	case "toc", "children", "recently-updated", "anchor":
		// navigation/dynamic macros carry no page content
	default:
		// Unknown macro: keep its rich text body if any, else nothing.
		if body := findChild(n, "ac:rich-text-body"); body != nil {
			renderBlocks(w, childNodes(body), depth)
		} else if body := macroBodyText(n, "ac:plain-text-body"); body != "" {
			blank(w)
			w.WriteString("```\n" + strings.TrimRight(body, "\n") + "\n```\n")
			blank(w)
		}
	}
}

func findChild(n *xhtml.Node, name string) *xhtml.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.ElementNode && tag(c) == name {
			return c
		}
	}
	return nil
}

func renderImage(w *strings.Builder, n *xhtml.Node) {
	alt, src := "", ""
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xhtml.ElementNode {
			continue
		}
		switch tag(c) {
		case "ri:url":
			src = attr(c, "ri:value")
		case "ri:attachment":
			alt = attr(c, "ri:filename")
		}
	}
	if alt == "" {
		alt = attr(n, "ac:alt")
	}
	if src == "" && alt != "" {
		src = alt // attachment reference: keep the filename as the target
	}
	if src != "" {
		w.WriteString("![" + alt + "](" + src + ")")
	}
}

func renderInline(w *strings.Builder, nodes []*xhtml.Node) {
	for _, n := range nodes {
		switch {
		case n.Type == xhtml.TextNode:
			w.WriteString(n.Data)
		case n.Type != xhtml.ElementNode:
			// ignore
		default:
			renderInlineElement(w, n)
		}
	}
}

func renderInlineElement(w *strings.Builder, n *xhtml.Node) {
	switch tag(n) {
	case "strong", "b":
		w.WriteString("**")
		renderInline(w, childNodes(n))
		w.WriteString("**")
	case "em", "i":
		w.WriteString("*")
		renderInline(w, childNodes(n))
		w.WriteString("*")
	case "del", "s", "strike":
		w.WriteString("~~")
		renderInline(w, childNodes(n))
		w.WriteString("~~")
	case "code":
		w.WriteString("`" + textContent(n) + "`")
	case "a":
		text := strings.TrimSpace(textContent(n))
		href := attr(n, "href")
		if href == "" || text == "" {
			w.WriteString(text)
		} else {
			w.WriteString("[" + text + "](" + href + ")")
		}
	case "br":
		w.WriteString("\n")
	case "img":
		src := attr(n, "src")
		if src != "" {
			w.WriteString("![" + attr(n, "alt") + "](" + src + ")")
		}
	case "ac:link":
		renderACLink(w, n)
	case "ac:image":
		renderImage(w, n)
	case "ac:structured-macro":
		// Inline macros: status renders as inline code; anything else keeps
		// its children (block-level macros are handled in renderBlock).
		if attr(n, "ac:name") == "status" {
			if t := macroParam(n, "title"); t != "" {
				w.WriteString("`" + t + "`")
			}
		} else {
			renderInline(w, childNodes(n))
		}
	case "ac:emoticon":
		if name := attr(n, "ac:name"); name != "" {
			w.WriteString(":" + name + ":")
		}
	case "span", "sub", "sup", "u", "small", "time":
		renderInline(w, childNodes(n))
	default:
		// Unknown inline: keep the text.
		renderInline(w, childNodes(n))
	}
}

// renderACLink handles <ac:link> with ri:page / ri:url / ri:user targets.
func renderACLink(w *strings.Builder, n *xhtml.Node) {
	body := macroBodyText(n, "ac:plain-text-link-body")
	href, target := "", ""
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != xhtml.ElementNode {
			continue
		}
		switch tag(c) {
		case "ri:url":
			href = attr(c, "ri:value")
		case "ri:page":
			target = attr(c, "ri:content-title")
		case "ri:user":
			target = "@" + attr(c, "ri:username")
		case "ri:attachment":
			target = attr(c, "ri:filename")
		}
	}
	text := body
	if text == "" {
		text = target
	}
	if text == "" {
		text = href
	}
	if href != "" && text != "" {
		w.WriteString("[" + text + "](" + href + ")")
		return
	}
	w.WriteString(text)
}
