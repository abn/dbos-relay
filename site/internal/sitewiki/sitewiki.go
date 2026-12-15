// Package sitewiki renders the docs/ OKF bundle into static HTML for the
// Cloudflare Workers site. Workers serves whatever static files land in site/,
// so this runs at build time (make site) and emits site/wiki/**.
package sitewiki

import (
	"bytes"
	"encoding/json"
	"fmt"
	stdhtml "html"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"gopkg.in/yaml.v3"
)

// Section is a top-level docs/ directory (usage, design, adr, ...).
type Section struct {
	ID    string // directory name
	Title string // display title
	Pages []Page
}

// Page is one rendered doc page.
type Page struct {
	Section string
	Slug    string // relative path without extension, e.g. usage/quickstart
	Title   string
	Type    string
	Status  string
	// Order places the page within its section; HasOrder keeps an explicit 0
	// distinct from an unset frontmatter field.
	Order        int
	HasOrder     bool
	Body         string // rendered HTML body (without H1, which is the title)
	TOC          []TOCEntry
	searchChunks []rawSearchChunk
}

// TOCEntry is a heading in the page body.
type TOCEntry struct {
	ID    string
	Level int
	Text  string
}

// Renderer renders the docs bundle.
type Renderer struct {
	md       goldmark.Markdown
	sections []Section
	version  string
}

// New builds a renderer. root is the docs/ directory.
func New(root string) (*Renderer, error) {
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.Table),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(
			html.WithUnsafe(),
			renderer.WithNodeRenderers(
				util.Prioritized(newCustomRenderer(), 500),
			),
		),
	)
	r := &Renderer{
		md:      md,
		version: readReleaseVersion(root),
	}
	if err := r.load(root); err != nil {
		return nil, err
	}
	return r, nil
}

// Version returns the release version string.
func (r *Renderer) Version() string {
	if r.version != "" {
		return r.version
	}
	return "0.2.1"
}

func readReleaseVersion(docsRoot string) string {
	manifestPath := filepath.Join(docsRoot, "..", ".release-please-manifest.json")
	if data, err := os.ReadFile(manifestPath); err == nil {
		var m map[string]string
		if err := json.Unmarshal(data, &m); err == nil {
			if v, ok := m["."]; ok && v != "" {
				return v
			}
		}
	}
	changelogPath := filepath.Join(docsRoot, "changelog.md")
	if data, err := os.ReadFile(changelogPath); err == nil {
		lines := strings.Split(string(data), "\n")
		for _, l := range lines {
			if strings.HasPrefix(l, "## [") {
				if end := strings.Index(l[4:], "]"); end != -1 {
					return l[4 : 4+end]
				}
			}
		}
	}
	return "0.2.1"
}

// Sections returns the sections in canonical order.
func (r *Renderer) Sections() []Section { return r.sections }

// RenderAll renders every page to site/wiki/. out is the site dir root.
func (r *Renderer) RenderAll(docsRoot, out string) error {
	for _, s := range r.sections {
		for _, p := range s.Pages {
			rel := p.Slug + ".html"
			if p.Slug == s.ID {
				rel = s.ID + "/index.html"
			}
			dst := filepath.Join(out, "wiki", filepath.Dir(rel))
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
			pageHTML := r.RenderPage(p)
			if err := os.WriteFile(filepath.Join(out, "wiki", rel), []byte(pageHTML), 0o644); err != nil {
				return err
			}
		}
	}
	// The bundle keeps an index.md for every directory, but the documentation
	// log is one page. Send the archive directory to the canonical log page
	// instead of rendering a second month index.
	for _, s := range r.sections {
		if s.ID != "logs" {
			continue
		}
		dir := filepath.Join(out, "wiki", "logs")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(logsRedirectHTML), 0o644); err != nil {
			return err
		}
	}

	// Write the shared stylesheet.
	css, err := CSS()
	if err != nil {
		return err
	}
	dir := filepath.Join(out, "wiki")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "wiki.css"), css, 0o644); err != nil {
		return err
	}

	// Write the search client script.
	searchJS, err := SearchJS()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "search.js"), searchJS, 0o644); err != nil {
		return err
	}

	// Write the search index.
	searchIndexJSON, err := r.SearchIndexJSON()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "search-index.json"), searchIndexJSON, 0o644); err != nil {
		return err
	}

	// Synchronize landing page titlebar version if index.html is present in out.
	_ = r.syncLandingPageVersion(out)
	return nil
}

var brandTagRegex = regexp.MustCompile(`<span class="brand-tag">.*?</span>`)

const logsRedirectHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta http-equiv="refresh" content="0; url=/wiki/log.html">
<link rel="canonical" href="/wiki/log.html">
<title>Documentation log</title>
</head>
<body>
<p>The documentation log is at <a href="/wiki/log.html">/wiki/log.html</a>.</p>
</body>
</html>
`

func (r *Renderer) syncLandingPageVersion(out string) error {
	indexPath := filepath.Join(out, "index.html")
	data, err := os.ReadFile(indexPath)
	if err != nil {
		return nil
	}
	expected := fmt.Sprintf(`<span class="brand-tag">v<!-- x-release-please-version -->%s<!-- /x-release-please-version --></span>`, r.Version())
	updated := brandTagRegex.ReplaceAll(data, []byte(expected))
	if !bytes.Equal(data, updated) {
		return os.WriteFile(indexPath, updated, 0o644)
	}
	return nil
}

// load walks the docs tree, building sections and pages.
func (r *Renderer) load(root string) error {
	dirs, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	sectionTitles := map[string]string{
		"":             "Documentation",
		"usage":        "Usage",
		"manual":       "Manual & Runbooks",
		"architecture": "Architecture",
		"design":       "Design",
		"protocol":     "Protocols",
		"testing":      "Testing",
		"discovery":    "Discovery",
		"adr":          "Decisions",
		"contribution": "Contribution",
		"logs":         "Documentation log",
	}
	order := []string{"", "usage", "manual", "architecture", "design", "protocol", "testing", "discovery", "adr", "contribution"}
	// Add any dirs not in the canonical order, sorted.
	var extra []string
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		found := false
		for _, o := range order {
			if o == d.Name() {
				found = true
				break
			}
		}
		if !found {
			extra = append(extra, d.Name())
		}
	}
	sort.Strings(extra)

	for _, name := range append(order, extra...) {
		if name == "" {
			if err := r.loadTopLevel(root); err != nil {
				return err
			}
			continue
		}
		dir := filepath.Join(root, name)
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			continue
		}
		title := sectionTitles[name]
		if title == "" {
			title = strings.Title(name)
		}
		sec, err := r.loadSection(dir, name, title)
		if err != nil {
			return err
		}
		r.sections = append(r.sections, sec)
	}
	return nil
}

func (r *Renderer) loadTopLevel(root string) error {
	sec := Section{ID: "", Title: "Documentation"}
	files, _ := filepath.Glob(filepath.Join(root, "*.md"))
	sort.Strings(files)
	for _, f := range files {
		base := strings.TrimSuffix(filepath.Base(f), ".md")
		p, err := r.parsePage("", base, f)
		if err != nil {
			return err
		}
		sec.Pages = append(sec.Pages, p)
	}
	if len(sec.Pages) > 0 {
		sortSectionPages(sec.Pages, "index", func(a, b Page) bool {
			return a.Slug < b.Slug
		})
		r.sections = append(r.sections, sec)
	}
	return nil
}

func (r *Renderer) loadSection(dir, id, title string) (Section, error) {
	sec := Section{ID: id, Title: title}
	var files []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		return sec, err
	}
	sort.Strings(files)
	for _, f := range files {
		rel, err := filepath.Rel(dir, f)
		if err != nil {
			return sec, err
		}
		rel = filepath.ToSlash(rel)
		if id == "logs" && rel == "index.md" {
			continue
		}
		slug := id + "/" + strings.TrimSuffix(rel, ".md")
		p, err := r.parsePage(id, slug, f)
		if err != nil {
			return sec, err
		}
		sec.Pages = append(sec.Pages, p)
	}
	sortSectionPages(sec.Pages, id+"/index", func(a, b Page) bool {
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.Slug < b.Slug
	})
	for i := range sec.Pages {
		p := &sec.Pages[i]
		if !strings.HasSuffix(p.Slug, "/index") {
			continue
		}
		dirSlug := strings.TrimSuffix(p.Slug, "index")
		// Nested directory indexes list their direct child pages. Top-level
		// section indexes keep their hand-written content.
		if strings.Count(strings.TrimSuffix(dirSlug, "/"), "/") < 1 {
			continue
		}
		var children []Page
		for _, other := range sec.Pages {
			if other.Slug == p.Slug || !strings.HasPrefix(other.Slug, dirSlug) {
				continue
			}
			rest := strings.TrimPrefix(other.Slug, dirSlug)
			if rest == "" || strings.Contains(rest, "/") {
				continue
			}
			children = append(children, other)
		}
		if len(children) == 0 {
			continue
		}
		sort.Slice(children, func(i, j int) bool {
			return children[i].Slug > children[j].Slug
		})
		var list strings.Builder
		list.WriteString(`<ul class="page-list">`)
		for _, child := range children {
			childTitle := child.Title
			if childTitle == "" {
				childTitle = child.Slug
			}
			fmt.Fprintf(&list, `<li><a href="/wiki/%s.html">%s</a></li>`, child.Slug, stdhtml.EscapeString(childTitle))
		}
		list.WriteString(`</ul>`)
		p.Body += list.String()
	}
	return sec, nil
}

// frontmatter holds the OKF fields we render.
type frontmatter struct {
	Title       string    `yaml:"title"`
	Type        string    `yaml:"type"`
	Description string    `yaml:"description"`
	Status      string    `yaml:"status"`
	OKFVersion  string    `yaml:"okf_version"`
	Order       pageOrder `yaml:"order"`
}

// pageOrder is the optional frontmatter order. Only a YAML integer sets it;
// another value type leaves the page unordered.
type pageOrder struct {
	Set   bool
	Value int
}

func (o *pageOrder) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode || n.Tag != "!!int" {
		return nil
	}
	var v int
	if err := n.Decode(&v); err != nil {
		return nil
	}
	o.Set = true
	o.Value = v
	return nil
}

// sortSectionPages orders a section's pages with its index first, then any
// explicit order from frontmatter, lowest first. Unordered pages follow the
// ordered ones and ties fall back to the section's usual order.
func sortSectionPages(pages []Page, indexSlug string, fallback func(a, b Page) bool) {
	sort.Slice(pages, func(i, j int) bool {
		a, b := pages[i], pages[j]
		if a.Slug == indexSlug || b.Slug == indexSlug {
			return a.Slug == indexSlug && b.Slug != indexSlug
		}
		if a.HasOrder || b.HasOrder {
			if !a.HasOrder {
				return false
			}
			if !b.HasOrder {
				return true
			}
			if a.Order != b.Order {
				return a.Order < b.Order
			}
		}
		return fallback(a, b)
	})
}

func (r *Renderer) parsePage(section, slug, file string) (Page, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Page{}, err
	}
	fm, body := splitFrontmatter(data)

	p := Page{Section: section, Slug: slug}
	p.Type = fm.Type
	p.Status = fm.Status
	p.Title = fm.Title
	if fm.Order.Set {
		p.Order = fm.Order.Value
		p.HasOrder = true
	}

	doc := r.md.Parser().Parse(text.NewReader(body))
	src := body
	usedIDs := map[string]int{}
	var h1 string
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch nn := n.(type) {
		case *ast.Link:
			nn.Destination = []byte(linkPath(p.Slug, string(nn.Destination)))
		case *ast.Blockquote:
			detectAlert(nn, src)
		}
		if h := headingText(n, src); h != "" && p.Title == "" && isH1(n) {
			h1 = h
			p.Title = h
		}
		if isHeading(n) && !isH1(n) {
			h := n.(*ast.Heading)
			headingVal := headingText(n, src)
			id := slugify(headingVal)
			if id == "" {
				id = "section"
			}
			if count, ok := usedIDs[id]; ok {
				usedIDs[id] = count + 1
				id = fmt.Sprintf("%s-%d", id, count+1)
			} else {
				usedIDs[id] = 1
			}
			h.SetAttribute([]byte("id"), []byte(id))
			if h.Level <= 3 {
				p.TOC = append(p.TOC, TOCEntry{
					ID:    id,
					Level: h.Level,
					Text:  headingVal,
				})
			}
		}
		return ast.WalkContinue, nil
	})

	if p.Title == "" {
		p.Title = h1
	}

	p.searchChunks = extractSearchChunks(doc, src, p.Title)

	var buf bytes.Buffer
	if err := r.md.Renderer().Render(&buf, src, doc); err != nil {
		return Page{}, err
	}
	p.Body = buf.String()
	return p, nil
}

func splitFrontmatter(data []byte) (frontmatter, []byte) {
	var fm frontmatter
	if !bytes.HasPrefix(data, []byte("---\n")) {
		return fm, data
	}
	end := bytes.Index(data[4:], []byte("\n---\n"))
	if end == -1 {
		return fm, data
	}
	_ = yaml.Unmarshal(data[4:4+end], &fm)
	return fm, data[4+end+5:]
}

func linkPath(fromSlug, href string) string {
	if strings.Contains(href, "://") || strings.HasPrefix(href, "#") || strings.HasPrefix(href, "mailto:") {
		return href
	}
	parts := strings.SplitN(href, "#", 2)
	p := parts[0]
	frag := ""
	if len(parts) == 2 {
		frag = "#" + parts[1]
	}
	if p == "" {
		return href
	}
	dir := path.Dir(fromSlug)
	if strings.HasSuffix(p, "/") {
		target := path.Clean(path.Join(dir, p))
		return "/wiki/" + target + "/index.html" + frag
	}
	target := path.Clean(path.Join(dir, p))
	target = strings.TrimSuffix(target, ".md")
	return "/wiki/" + target + ".html" + frag
}

func isHeading(n ast.Node) bool {
	_, ok := n.(*ast.Heading)
	return ok
}

func isH1(n ast.Node) bool {
	h, ok := n.(*ast.Heading)
	return ok && h.Level == 1
}

func headingText(n ast.Node, src []byte) string {
	h, ok := n.(*ast.Heading)
	if !ok {
		return ""
	}
	var b strings.Builder
	for c := h.FirstChild(); c != nil; c = c.NextSibling() {
		collectText(c, src, &b)
	}
	return strings.TrimSpace(b.String())
}

func collectText(n ast.Node, src []byte, b *strings.Builder) {
	switch nn := n.(type) {
	case *ast.Text:
		b.Write(nn.Segment.Value(src))
	case *ast.String:
		b.Write(nn.Value)
	case *ast.CodeSpan:
		for c := nn.FirstChild(); c != nil; c = c.NextSibling() {
			collectText(c, src, b)
		}
	default:
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			collectText(c, src, b)
		}
	}
}

func slugify(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_':
			b.WriteRune('-')
		}
	}
	res := b.String()
	for strings.Contains(res, "--") {
		res = strings.ReplaceAll(res, "--", "-")
	}
	return strings.Trim(res, "-")
}
