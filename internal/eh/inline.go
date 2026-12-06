package eh

import (
	"net/url"
	"strings"
)

// E-Hentai list pages accept exactly one inline_set token per request: it
// applies that setting to the account's active uconfig profile and renders the
// page with it. Two settings cannot be combined (space, comma, repeated or
// array forms are all ignored), so every list request must choose a single
// token.
const (
	// InlineSetLayoutExtended selects the Extended list layout: the richest
	// parseable view (full tag set, rating sprite, publish time, page count).
	InlineSetLayoutExtended = "dm_e"
	// InlineSetFavoritesPublished sorts /favorites.php by publish time, which
	// floats a gallery that received a newer version to the first page.
	InlineSetFavoritesPublished = "fs_p"
	// InlineSetFavoritesFavorited sorts /favorites.php by favorited time.
	InlineSetFavoritesFavorited = "fs_f"
)

// IsFavoritesSortToken reports whether token is one of the /favorites.php sort
// tokens, whose response ordering (and therefore cache identity) differs.
func IsFavoritesSortToken(token string) bool {
	return token == InlineSetFavoritesPublished || token == InlineSetFavoritesFavorited
}

// InlineSetToken returns the single inline_set token requested by extra,
// defaulting to the Extended list layout.
func InlineSetToken(extra url.Values) string {
	for _, v := range extra["inline_set"] {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return InlineSetLayoutExtended
}

// NormalizeInlineSet collapses inline_set to the single token that will
// actually be sent, so cache keys and upstream requests agree.
func NormalizeInlineSet(params url.Values) string {
	token := InlineSetToken(params)
	params.Set("inline_set", token)
	return token
}
