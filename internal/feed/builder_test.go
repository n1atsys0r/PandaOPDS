package feed

import (
	"encoding/json"
	"regexp"
	"testing"

	"pandaopds/internal/config"
	"pandaopds/internal/eh"
)

func TestPublicationKeepsOnlyRemovedRedundancyOut(t *testing.T) {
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

	if md["identifier"] != "urn:ehentai:gallery:123456:abcdef" {
		t.Fatalf("expected identity in identifier, got %v", md["identifier"])
	}
	if md["x:rating"] != 4.5 {
		t.Fatalf("x:rating=%v, want 4.5", md["x:rating"])
	}
	for _, key := range []string{"x:gid", "x:token", "x:category", "x:uploader", "publisher"} {
		if _, ok := md[key]; ok {
			t.Fatalf("publication still emits %q: %v", key, md)
		}
	}

	subjects, _ := md["subject"].([]map[string]any)
	category := subjectByName(t, subjects, "category:Doujinshi")
	if _, ok := category["scheme"]; ok {
		t.Fatalf("category subject must stay an ordinary tag: %#v", category)
	}
	if href := subjectLink(t, category)["href"]; href != "/opds/v2.0/gallery?category=Doujinshi" {
		t.Fatalf("category link href=%v", href)
	}
	uploader := subjectByName(t, subjects, "uploader:testuser")
	if href := subjectLink(t, uploader)["href"]; href != "/opds/v2.0/gallery?query=uploader%3Atestuser" {
		t.Fatalf("uploader link href=%v", href)
	}
	assertOnlyKnownCustomFields(t, pub)
}

// The uploader subject follows the category entry: an ordinary tag with name and
// search link, translated as 上传者:<name> only when tag translation is enabled.
func TestUploaderSubjectFollowsTranslationSwitch(t *testing.T) {
	plain := Builder{}.UploaderSubject("testuser")
	if plain["name"] != "uploader:testuser" {
		t.Fatalf("uploader subject name=%v", plain["name"])
	}
	translated := Builder{Settings: config.Settings{TagTranslationEnabled: true}, Translator: stubSubjectTranslator{}}.UploaderSubject("testuser")
	if translated["name"] != "上传者:testuser" {
		t.Fatalf("translated uploader subject name=%v", translated["name"])
	}
	if (Builder{}).UploaderSubject("  ") != nil {
		t.Fatal("empty uploader must not produce a subject")
	}
}

// Custom `x:*` members are the exception, not the rule: EH-only scalars, subject
// styling and the per-page thumbnail are allowed, everything else is standard.
func assertOnlyKnownCustomFields(t *testing.T, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal publication: %v", err)
	}
	allowed := map[string]bool{
		"x:rating": true, "x:titleJpn": true, "x:sizeBytes": true, "x:note": true,
		"x:reviews": true, "x:style": true, "x:thumbnail": true,
		"x:favorite": true, "x:favcat": true,
	}
	for _, match := range regexp.MustCompile(`"x:[A-Za-z]+"`).FindAllString(string(raw), -1) {
		key := match[1 : len(match)-1]
		if !allowed[key] {
			t.Fatalf("unexpected custom field %q in %s", key, raw)
		}
	}
}

// A favorites list page is the only list that proves a favorite folder, so only
// those items may carry the state. Other lists must stay silent instead of
// claiming the gallery is not favorited.
func TestPublicationEmitsFavoriteStateOnlyWhenProven(t *testing.T) {
	b := Builder{Settings: config.Settings{EHSite: "e-hentai"}}
	plain := b.Publication(eh.GalleryListItem{GID: 1, Token: "aa"}, false)["metadata"].(map[string]any)
	if _, ok := plain["x:favorite"]; ok {
		t.Fatalf("list item without a proven folder emitted x:favorite: %v", plain)
	}
	if _, ok := plain["x:favcat"]; ok {
		t.Fatalf("list item without a proven folder emitted x:favcat: %v", plain)
	}

	folder := 6
	favorited := b.Publication(eh.GalleryListItem{GID: 2, Token: "bb", Favcat: &folder}, false)["metadata"].(map[string]any)
	if got := favorited["x:favorite"]; got != true {
		t.Fatalf("favorites item x:favorite=%v, want true", got)
	}
	if got := favorited["x:favcat"]; got != folder {
		t.Fatalf("favorites item x:favcat=%v, want %d", got, folder)
	}
	assertOnlyKnownCustomFields(t, favorited)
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
