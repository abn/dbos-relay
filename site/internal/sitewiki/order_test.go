package sitewiki_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abn/relay/site/internal/sitewiki"
)

func writeDoc(t *testing.T, root, rel, content string) {
	t.Helper()
	target := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func sectionSlugs(s sitewiki.Section) []string {
	out := make([]string, len(s.Pages))
	for i, p := range s.Pages {
		out[i] = p.Slug
	}
	return out
}

func findSection(t *testing.T, sections []sitewiki.Section, id string) sitewiki.Section {
	t.Helper()
	for _, s := range sections {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("section %q not found", id)
	return sitewiki.Section{}
}

func TestRenderer_FrontmatterOrderSortsSectionPages(t *testing.T) {
	dir := t.TempDir()
	writeDoc(t, dir, "index.md", "---\ntitle: Home\norder: 99\n---\n# Home\n")
	writeDoc(t, dir, "zulu.md", "---\ntitle: Zulu\norder: 1\n---\n# Zulu\n")
	writeDoc(t, dir, "alpha.md", "---\ntitle: Alpha\norder: 2\n---\n# Alpha\n")
	writeDoc(t, dir, "unordered-b.md", "---\ntitle: Zulu\n---\n# Zulu\n")
	writeDoc(t, dir, "unordered-a.md", "---\ntitle: Alpha\n---\n# Alpha\n")

	writeDoc(t, dir, "guide/index.md", "---\ntitle: Guide\norder: 99\n---\n# Guide\n")
	writeDoc(t, dir, "guide/negative.md", "---\ntitle: Negative\norder: -1\n---\n# Negative\n")
	writeDoc(t, dir, "guide/zero.md", "---\ntitle: Zero\norder: 0\n---\n# Zero\n")
	writeDoc(t, dir, "guide/zzz.md", "---\ntitle: Alpha\norder: 1\n---\n# Alpha\n")
	writeDoc(t, dir, "guide/aaa.md", "---\ntitle: Zebra\norder: 1\n---\n# Zebra\n")
	writeDoc(t, dir, "guide/dup-b.md", "---\ntitle: Dup\norder: 5\n---\n# Dup\n")
	writeDoc(t, dir, "guide/dup-a.md", "---\ntitle: Dup\norder: 5\n---\n# Dup\n")
	writeDoc(t, dir, "guide/aa-unordered.md", "---\ntitle: Mango\n---\n# Mango\n")
	writeDoc(t, dir, "guide/zz-unordered.md", "---\ntitle: Aardvark\n---\n# Aardvark\n")

	r, err := sitewiki.New(dir)
	if err != nil {
		t.Fatalf("sitewiki.New failed: %v", err)
	}
	sections := r.Sections()
	if len(sections) != 2 {
		t.Fatalf("got %d sections, want 2", len(sections))
	}

	wantRoot := []string{"index", "zulu", "alpha", "unordered-a", "unordered-b"}
	if got := sectionSlugs(sections[0]); strings.Join(got, ",") != strings.Join(wantRoot, ",") {
		t.Errorf("root pages = %v, want %v", got, wantRoot)
	}
	wantGuide := []string{
		"guide/index",
		"guide/negative",
		"guide/zero",
		"guide/zzz",
		"guide/aaa",
		"guide/dup-a",
		"guide/dup-b",
		"guide/zz-unordered",
		"guide/aa-unordered",
	}
	if got := sectionSlugs(sections[1]); strings.Join(got, ",") != strings.Join(wantGuide, ",") {
		t.Errorf("guide pages = %v, want %v", got, wantGuide)
	}

	out := t.TempDir()
	if err := r.RenderAll(dir, out); err != nil {
		t.Fatalf("RenderAll failed: %v", err)
	}
	htmlBytes, err := os.ReadFile(filepath.Join(out, "wiki", "guide", "index.html"))
	if err != nil {
		t.Fatalf("read rendered guide index: %v", err)
	}
	html := string(htmlBytes)
	sidebarOrder := []string{
		`href="/wiki/guide/negative.html"`,
		`href="/wiki/guide/zero.html"`,
		`href="/wiki/guide/zzz.html"`,
		`href="/wiki/guide/aaa.html"`,
		`href="/wiki/guide/dup-a.html"`,
		`href="/wiki/guide/dup-b.html"`,
		`href="/wiki/guide/zz-unordered.html"`,
		`href="/wiki/guide/aa-unordered.html"`,
	}
	prev := -1
	for _, item := range sidebarOrder {
		i := strings.Index(html, item)
		if i < 0 {
			t.Fatalf("sidebar is missing %s:\n%s", item, html)
		}
		if i < prev {
			t.Errorf("sidebar item %s is out of order:\n%s", item, html)
		}
		prev = i
	}
}

func TestRenderer_FrontmatterOrderIgnoresNonInteger(t *testing.T) {
	dir := t.TempDir()
	writeDoc(t, dir, "index.md", "---\ntitle: Home\n---\n# Home\n")
	writeDoc(t, dir, "guide/index.md", "---\ntitle: Guide\n---\n# Guide\n")
	writeDoc(t, dir, "guide/valid.md", "---\ntitle: Zulu valid\norder: 10\n---\n# Zulu valid\n")
	writeDoc(t, dir, "guide/quoted.md", "---\ntitle: Alpha quoted\norder: \"1\"\n---\n# Alpha quoted\n")
	writeDoc(t, dir, "guide/float.md", "---\ntitle: Beta float\norder: 2.5\n---\n# Beta float\n")
	writeDoc(t, dir, "guide/bool.md", "---\ntitle: Gamma bool\norder: true\n---\n# Gamma bool\n")

	r, err := sitewiki.New(dir)
	if err != nil {
		t.Fatalf("sitewiki.New failed: %v", err)
	}
	want := []string{"guide/index", "guide/valid", "guide/quoted", "guide/float", "guide/bool"}
	if got := sectionSlugs(r.Sections()[1]); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("guide pages = %v, want %v", got, want)
	}
}

func TestRenderer_ActualDocsPageOrder(t *testing.T) {
	docsRoot := "../../../docs"
	if _, err := os.Stat(docsRoot); err != nil {
		t.Skipf("docs directory not found: %v", err)
	}
	r, err := sitewiki.New(docsRoot)
	if err != nil {
		t.Fatalf("sitewiki.New failed: %v", err)
	}
	sections := r.Sections()

	wantRoot := []string{"index", "overview", "changelog", "log"}
	if got := sectionSlugs(findSection(t, sections, "")); strings.Join(got, ",") != strings.Join(wantRoot, ",") {
		t.Errorf("root pages = %v, want %v", got, wantRoot)
	}

	wantUsage := []string{
		"usage/index",
		"usage/quickstart",
		"usage/from-conductor",
		"usage/direct",
		"usage/declarative",
		"usage/operations",
		"usage/doctor",
		"usage/retention",
		"usage/autoscaling",
		"usage/hardening",
		"usage/conformance",
		"usage/supported-sdks",
	}
	if got := sectionSlugs(findSection(t, sections, "usage")); strings.Join(got, ",") != strings.Join(wantUsage, ",") {
		t.Errorf("usage pages = %v, want %v", got, wantUsage)
	}

	wantDiscovery := []string{
		"discovery/index",
		"discovery/provenance",
		"discovery/rest-surface",
		"discovery/authz",
		"discovery/client-behaviour",
		"discovery/dashboard-reuse",
		"discovery/recovery-params",
		"discovery/metrics-alerting",
		"discovery/Batteries",
	}
	if got := sectionSlugs(findSection(t, sections, "discovery")); strings.Join(got, ",") != strings.Join(wantDiscovery, ",") {
		t.Errorf("discovery pages = %v, want %v", got, wantDiscovery)
	}

	wantADR := []string{
		"adr/index",
		"adr/0001-clean-room-derivation",
		"adr/0002-licence-and-project-naming",
		"adr/0003-implementation-language",
		"adr/0004-data-plane-via-sdk-client",
		"adr/0005-rejected-executor-sidecar",
		"adr/0006-rejected-tsnet-connectivity-tunnel",
		"adr/0007-rejected-native-postgres-extension",
		"adr/0008-alerting-rule-extensions",
		"adr/0009-dashboard-web-stack",
		"adr/0010-openapi-redistribution",
		"adr/0011-dual-engine-storage-architecture",
		"adr/0012-autoscaling-policy-support",
		"adr/0013-out-of-line-workflow-payloads",
		"adr/0014-connector-optional-positioning",
		"adr/0015-direct-mode-system-database",
		"adr/0016-relay-owned-api-contract",
	}
	if got := sectionSlugs(findSection(t, sections, "adr")); strings.Join(got, ",") != strings.Join(wantADR, ",") {
		t.Errorf("adr pages = %v, want %v", got, wantADR)
	}
}
