package subscription

import (
	"errors"
	"sort"
	"strings"

	"pandaopds/internal/eh"
)

// maxExcludedTags bounds the stored exclusion list so a query payload cannot
// grow without limit.
const maxExcludedTags = 50

// NormalizeExcludedTag turns user input into the canonical EH tag form
// "namespace:key": leading "-" markers are dropped, the key loses the quotes
// search syntax requires, whitespace is collapsed and the result is lowercased.
func NormalizeExcludedTag(raw string) (string, error) {
	tag := strings.TrimSpace(raw)
	tag = strings.TrimSpace(strings.TrimPrefix(tag, "-"))
	namespace, key, found := strings.Cut(tag, ":")
	namespace = strings.ToLower(strings.Join(strings.Fields(namespace), " "))
	key = strings.ToLower(strings.Join(strings.Fields(key), " "))
	key = strings.TrimSpace(strings.Trim(key, `"`))
	key = strings.ToLower(strings.Join(strings.Fields(key), " "))
	if !found || namespace == "" || key == "" {
		return "", errors.New("excluded tags must use the namespace:key form")
	}
	return namespace + ":" + key, nil
}

// NormalizeExcludedTags normalizes, de-duplicates, sorts and bounds a list of
// excluded tags. Sorted output keeps Store.Update's query comparison stable.
func NormalizeExcludedTags(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		tag, err := NormalizeExcludedTag(item)
		if err != nil {
			return nil, err
		}
		if seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	sort.Strings(out)
	if len(out) > maxExcludedTags {
		return nil, errors.New("at most 50 excluded tags are supported")
	}
	return out, nil
}

// subscriptionExcludedTags reads the stored exclusion list. Values written by
// the API are already canonical; anything unparsable is a configuration error.
func subscriptionExcludedTags(query map[string]any) ([]string, error) {
	raw, exists := query["excluded_tags"]
	if !exists || raw == nil {
		return nil, nil
	}
	list, ok := stringSlice(raw)
	if !ok {
		return nil, errors.New("excluded_tags must be an array of tag names")
	}
	return NormalizeExcludedTags(list)
}

// subscriptionExcludedFavcats reads the stored favorites exclusion list. It is
// only meaningful for the whole-favorites preset: a single-folder preset is
// already scoped upstream, so excluding a folder there would be meaningless.
func subscriptionExcludedFavcats(query map[string]any) ([]int, error) {
	raw, exists := query["excluded_favcats"]
	if !exists || raw == nil {
		return nil, nil
	}
	if stringVal(query["preset"]) != "favorites" {
		return nil, errors.New("excluded_favcats requires the favorites preset")
	}
	ids, ok := intSlice(raw)
	if !ok {
		return nil, errors.New("excluded_favcats must be numeric favorite category IDs")
	}
	out := make([]int, 0, len(ids))
	seen := map[int]bool{}
	for _, id := range ids {
		if id < 0 || id > 9 {
			return nil, errors.New("favorite category IDs must be integers from 0 to 9")
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Ints(out)
	return out, nil
}

// filterSubscriptionExclusions drops galleries matched by the subscription's
// secondary filters before they reach Store.AddPage. Dropping here is what
// keeps excluded galleries out of subscription_items and therefore out of the
// automatic archive dispatch. Missing metadata fails open: an item without tags
// or without a resolved favcat is kept.
func filterSubscriptionExclusions(items []eh.GalleryListItem, query map[string]any) ([]eh.GalleryListItem, error) {
	tags, err := subscriptionExcludedTags(query)
	if err != nil {
		return nil, err
	}
	favcats, err := subscriptionExcludedFavcats(query)
	if err != nil {
		return nil, err
	}
	if len(tags) == 0 && len(favcats) == 0 {
		return items, nil
	}
	excluded := make(map[string]bool, len(tags))
	for _, tag := range tags {
		excluded[tag] = true
	}
	out := make([]eh.GalleryListItem, 0, len(items))
	for _, item := range items {
		if item.Favcat != nil && containsInt(favcats, *item.Favcat) {
			continue
		}
		if excludedTagMatches(item.Tags, excluded) {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

func excludedTagMatches(tags []eh.GalleryTag, excluded map[string]bool) bool {
	if len(excluded) == 0 {
		return false
	}
	for _, tag := range tags {
		if excluded[strings.ToLower(tag.String())] {
			return true
		}
	}
	return false
}

func stringSlice(v any) ([]string, bool) {
	switch xs := v.(type) {
	case []any:
		out := make([]string, 0, len(xs))
		for _, x := range xs {
			s, ok := x.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	case []string:
		return xs, true
	default:
		return nil, false
	}
}
