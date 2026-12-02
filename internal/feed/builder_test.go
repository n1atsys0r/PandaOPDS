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
