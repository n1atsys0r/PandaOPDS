package subscription

import (
	"reflect"
	"testing"

	"pandaopds/internal/eh"
)

func TestNormalizeExcludedTag(t *testing.T) {
	cases := map[string]string{
		"female:big breasts":       "female:big breasts",
		`female:"big breasts"`:     "female:big breasts",
		"-female:Big Breasts":      "female:big breasts",
		"  female:  big   breasts": "female:big breasts",
		`male:"sole male"`:         "male:sole male",
		"language:chinese":         "language:chinese",
	}
	for in, want := range cases {
		got, err := NormalizeExcludedTag(in)
		if err != nil {
			t.Fatalf("NormalizeExcludedTag(%q) error: %v", in, err)
		}
		if got != want {
			t.Fatalf("NormalizeExcludedTag(%q)=%q, want %q", in, got, want)
		}
	}
	for _, bad := range []string{"", "female", "female:", ":big breasts", "-"} {
		if _, err := NormalizeExcludedTag(bad); err == nil {
			t.Fatalf("NormalizeExcludedTag(%q) accepted an invalid tag", bad)
		}
	}
}

func TestNormalizeExcludedTagsDeduplicatesAndSorts(t *testing.T) {
	got, err := NormalizeExcludedTags([]string{"other:ai generated", `female:"big breasts"`, "FEMALE:Big Breasts"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"female:big breasts", "other:ai generated"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("NormalizeExcludedTags=%v, want %v", got, want)
	}
	if got, err := NormalizeExcludedTags(nil); err != nil || got != nil {
		t.Fatalf("empty input returned %v err=%v", got, err)
	}
}

func TestFilterSubscriptionExclusionsExcludesMatchingTagsAndFavcats(t *testing.T) {
	favcat := func(n int) *int { return &n }
	items := []eh.GalleryListItem{
		{GID: 1, Favcat: favcat(3), Tags: []eh.GalleryTag{{Namespace: "female", Key: "big breasts"}}},
		{GID: 2, Favcat: favcat(2), Tags: []eh.GalleryTag{{Namespace: "female", Key: "big breasts"}}},
		{GID: 3, Favcat: favcat(2), Tags: []eh.GalleryTag{{Namespace: "language", Key: "chinese"}}},
		{GID: 4, Favcat: nil, Tags: nil},
	}
	query := map[string]any{
		"preset":           "favorites",
		"excluded_tags":    []any{"female:big breasts"},
		"excluded_favcats": []any{float64(3)},
	}
	got, err := filterSubscriptionExclusions(items, query)
	if err != nil {
		t.Fatal(err)
	}
	var gids []int
	for _, item := range got {
		gids = append(gids, item.GID)
	}
	if !reflect.DeepEqual(gids, []int{3, 4}) {
		t.Fatalf("kept gids=%v, want [3 4]", gids)
	}
}

func TestFilterSubscriptionExclusionsKeepsItemsWithMissingMetadata(t *testing.T) {
	// Missing tags and an unresolved favcat both fail open: the item is kept so
	// a degraded list layout cannot silently suppress new galleries.
	items := []eh.GalleryListItem{{GID: 7, Favcat: nil, Tags: nil}}
	query := map[string]any{
		"preset":           "favorites",
		"excluded_tags":    []any{"female:big breasts"},
		"excluded_favcats": []any{float64(0), float64(9)},
	}
	got, err := filterSubscriptionExclusions(items, query)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].GID != 7 {
		t.Fatalf("kept=%v, want the metadata-less item", got)
	}
}

func TestFilterSubscriptionExclusionsRequiresFavoritesPreset(t *testing.T) {
	items := []eh.GalleryListItem{{GID: 1, Favcat: nil}}
	for _, preset := range []string{"latest", "favorites:3"} {
		query := map[string]any{"preset": preset, "excluded_favcats": []any{float64(3)}}
		if _, err := filterSubscriptionExclusions(items, query); err == nil {
			t.Fatalf("preset %q accepted excluded_favcats", preset)
		}
	}
	if _, err := filterSubscriptionExclusions(items, map[string]any{"preset": "latest", "excluded_tags": []any{"female:big breasts"}}); err != nil {
		t.Fatalf("tag exclusion rejected for a non-favorites preset: %v", err)
	}
}

func TestFilterSubscriptionExclusionsNoFiltersReturnsInput(t *testing.T) {
	items := []eh.GalleryListItem{{GID: 1}}
	got, err := filterSubscriptionExclusions(items, map[string]any{"preset": "latest"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].GID != 1 {
		t.Fatalf("got=%v, want the input unchanged", got)
	}
}
