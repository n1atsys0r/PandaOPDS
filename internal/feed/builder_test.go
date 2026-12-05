package feed

import (
	"testing"

	"pandaopds/internal/config"
	"pandaopds/internal/eh"
)

func TestPublicationIncludesExtraMetadata(t *testing.T) {
	count := 42
	item := eh.GalleryListItem{
		GID:       123456,
		Token:     "abcdef",
		Title:     "[Author] Example Gallery",
		Category:  "Doujinshi",
		Rating:    4.5,
		Uploader:  "testuser",
		PageCount: &count,
	}
	b := Builder{Settings: config.Settings{EHSite: "e-hentai"}}
	pub := b.Publication(item, false)
	md, ok := pub["metadata"].(map[string]any)
	if !ok {
		t.Fatalf("expected metadata in publication")
	}

	if md["x:gid"] != 123456 {
		t.Fatalf("expected x:gid 123456, got %v", md["x:gid"])
	}
	if md["x:token"] != "abcdef" {
		t.Fatalf("expected x:token abcdef, got %v", md["x:token"])
	}
	if md["x:category"] != "Doujinshi" {
		t.Fatalf("expected x:category Doujinshi, got %v", md["x:category"])
	}
	if md["x:rating"] != 4.5 {
		t.Fatalf("expected x:rating 4.5, got %v", md["x:rating"])
	}
	if md["x:uploader"] != "testuser" {
		t.Fatalf("expected x:uploader testuser, got %v", md["x:uploader"])
	}
}

func TestDisplayCategoryKeepsNativeNameWithoutTranslator(t *testing.T) {
	if got := (Builder{}).DisplayCategory("Manga"); got != "Manga" {
		t.Fatalf("DisplayCategory without translator=%q, want Manga", got)
	}
	if got := (Builder{}).DisplayCategory(""); got != "" {
		t.Fatalf("DisplayCategory of empty category=%q, want empty", got)
	}
}

func TestHasWebtoonTag(t *testing.T) {
	cases := []struct {
		name string
		tags []eh.GalleryTag
		want bool
	}{
		{name: "other:webtoon", tags: []eh.GalleryTag{{Namespace: "other", Key: "webtoon"}}, want: true},
		{name: "o:webtoon uppercase", tags: []eh.GalleryTag{{Namespace: "O", Key: "Webtoon"}}, want: true},
		{name: "chinese alias", tags: []eh.GalleryTag{{Namespace: "其他", Key: "条漫"}}, want: true},
		{name: "unsplit key", tags: []eh.GalleryTag{{Key: "other:webtoon"}}, want: true},
		{name: "other tag", tags: []eh.GalleryTag{{Namespace: "other", Key: "full color"}}, want: false},
		{name: "empty", tags: nil, want: false},
	}
	for _, tc := range cases {
		if got := HasWebtoonTag(tc.tags); got != tc.want {
			t.Fatalf("%s: HasWebtoonTag=%v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestPublicationWebtoonReadingProgression(t *testing.T) {
	b := Builder{Settings: config.Settings{EHSite: "e-hentai"}}
	count := 10

	webtoonPub := b.Publication(eh.GalleryListItem{
		GID:       100,
		Token:     "abc123",
		Title:     "Webtoon Title",
		PageCount: &count,
		Tags:      []eh.GalleryTag{{Namespace: "other", Key: "webtoon"}},
	}, false)
	if got := webtoonPub["metadata"].(map[string]any)["readingProgression"]; got != "ttb" {
		t.Fatalf("webtoon readingProgression=%v, want ttb", got)
	}

	normalPub := b.Publication(eh.GalleryListItem{
		GID:       101,
		Token:     "def456",
		Title:     "Normal Title",
		PageCount: &count,
		Tags:      []eh.GalleryTag{{Namespace: "other", Key: "full color"}},
	}, false)
	if _, exists := normalPub["metadata"].(map[string]any)["readingProgression"]; exists {
		t.Fatalf("non-webtoon publication should not emit readingProgression")
	}
}

type stubSubjectTranslator struct{}

func (stubSubjectTranslator) DisplayTag(namespace, key string) (string, bool) {
	return "译:" + key, true
}

func (stubSubjectTranslator) DisplayCategory(category string) string {
	return "分类:" + category
}

func subjectByName(t *testing.T, subjects []map[string]any, name string) map[string]any {
	t.Helper()
	for _, s := range subjects {
		if s["name"] == name {
			return s
		}
	}
	t.Fatalf("subject %q not found in %#v", name, subjects)
	return nil
}

func subjectLink(t *testing.T, subject map[string]any) map[string]any {
	t.Helper()
	links, ok := subject["links"].([]map[string]any)
	if !ok || len(links) != 1 {
		t.Fatalf("subject links=%#v, want exactly one link", subject["links"])
	}
	return links[0]
}

func TestSubjectsLinkToInstantiatedOpenSearchQuery(t *testing.T) {
	b := Builder{Settings: config.Settings{PublicBaseURL: "https://reader.example"}}
	subjects := b.Subjects([]eh.GalleryTag{{Namespace: "female", Key: "netorare", Status: "confidence"}}, "Manga", false)
	if len(subjects) != 2 {
		t.Fatalf("subjects=%#v", subjects)
	}
	tagLink := subjectLink(t, subjectByName(t, subjects, "female:netorare"))
	if tagLink["href"] != "https://reader.example/opds/v2.0/gallery?query=female%3Anetorare" {
		t.Fatalf("tag link href=%v", tagLink["href"])
	}
	if tagLink["rel"] != "search" || tagLink["type"] != MIMEOPDSAcq {
		t.Fatalf("tag link=%#v", tagLink)
	}
	categoryLink := subjectLink(t, subjectByName(t, subjects, "category:Manga"))
	if categoryLink["href"] != "https://reader.example/opds/v2.0/gallery?category=Manga" {
		t.Fatalf("category link href=%v", categoryLink["href"])
	}
}

// Translated names must not leak into links: the query keeps the native
// namespace:key so the search survives TAG_TRANSLATION_ENABLED.
func TestSubjectsKeepNativeSearchTermsWhenTranslated(t *testing.T) {
	b := Builder{Settings: config.Settings{EHSite: "e-hentai"}, Translator: stubSubjectTranslator{}}
	subjects := b.Subjects([]eh.GalleryTag{{Namespace: "female", Key: "netorare", Status: "confidence"}}, "Manga", false)
	tagSubject := subjectByName(t, subjects, "译:netorare")
	if href := subjectLink(t, tagSubject)["href"]; href != "/opds/v2.0/gallery?query=female%3Anetorare" {
		t.Fatalf("tag link href=%v, want native term", href)
	}
	categorySubject := subjectByName(t, subjects, "分类:Manga")
	if href := subjectLink(t, categorySubject)["href"]; href != "/opds/v2.0/gallery?category=Manga" {
		t.Fatalf("category link href=%v, want native category", href)
	}
}

// Multi-word tag values are quoted exactly like the server's own search terms,
// otherwise "female:big breasts" would search tag female:big plus free text.
func TestSubjectsQuoteMultiWordTagTerms(t *testing.T) {
	b := Builder{}
	subjects := b.Subjects([]eh.GalleryTag{{Namespace: "female", Key: "big breasts", Status: "confidence"}}, "Artist CG", false)
	if href := subjectLink(t, subjectByName(t, subjects, "female:big breasts"))["href"]; href != "/opds/v2.0/gallery?query=female%3A%22big+breasts%24%22" {
		t.Fatalf("quoted tag link href=%v", href)
	}
	if href := subjectLink(t, subjectByName(t, subjects, "category:Artist CG"))["href"]; href != "/opds/v2.0/gallery?category=Artist+CG" {
		t.Fatalf("spaced category link href=%v", href)
	}
}

// Unsplit tags (no namespace) must not produce a leading colon in the query.
func TestSubjectsLinkUnsplitTagTerm(t *testing.T) {
	b := Builder{}
	subjects := b.Subjects([]eh.GalleryTag{{Key: "other:webtoon", Status: "confidence"}}, "", false)
	if len(subjects) != 1 {
		t.Fatalf("subjects=%#v", subjects)
	}
	if href := subjectLink(t, subjects[0])["href"]; href != "/opds/v2.0/gallery?query=other%3Awebtoon" {
		t.Fatalf("link href=%v", href)
	}
}

// OPDS 2.0 has no `context` member on Publication; strict clients (e.g. Stump,
// which types it as a string) reject the whole feed. The JSON-LD context, when
// emitted, belongs on the document root as `@context`.
func TestPublicationsOmitContextAndDocumentsDeclareRootContext(t *testing.T) {
	count := 12
	item := eh.GalleryListItem{GID: 42, Token: "token42", Title: "Fixture", PageCount: &count}
	b := Builder{Settings: config.Settings{EHSite: "e-hentai"}}
	pub := b.Publication(item, false)
	if _, ok := pub["context"]; ok {
		t.Fatalf("publication must not emit context: %#v", pub)
	}
	if _, ok := pub["@context"]; ok {
		t.Fatalf("context belongs on the document root, not the publication: %#v", pub)
	}

	docs := map[string]map[string]any{
		"acquisition":  b.Acquisition("Fixture", "urn:test", "/opds/v2.0/gallery", []map[string]any{pub}, "", nil),
		"navigation":   b.NavigationDocument(nil, []map[string]any{{"metadata": map[string]any{"title": "Group"}, "publications": []map[string]any{pub}}}),
		"navigation20": b.NavigationDocument([]map[string]any{{"title": "Latest", "href": "/opds/v2.0/gallery", "type": MIMEOPDSAcq}}, nil),
	}
	for name, doc := range docs {
		if got := doc["@context"]; got != RWPMContext {
			t.Fatalf("%s document @context=%v, want %q", name, got, RWPMContext)
		}
	}
}
