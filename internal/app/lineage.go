package app

import (
	"strings"

	"pandaopds/internal/eh"
)

// ingestLineage links a freshly ingested archive identity to a previously
// archived version of the same work. Every input comes from the gdata snapshot
// that the archive already stored, so this never issues an upstream request.
func (s *Server) ingestLineage(gid int, token string) {
	if s == nil || s.Store == nil || gid <= 0 || token == "" {
		return
	}
	go func() {
		if err := s.applyLineage(gid, token); err != nil && s.Logger != nil {
			s.Logger.Printf("archive lineage: gid %d not linked: %v", gid, err)
		}
	}()
}

// applyLineage marks the closest local predecessor as superseded and hands its
// reading progress over to the new identity. It is a no-op when the lineage is
// unknown, reversed, or resolves to the same shelf.
func (s *Server) applyLineage(gid int, token string) error {
	target := eh.GalleryRef{GID: gid, Token: strings.ToLower(token)}
	snapshot, ok := s.Store.GetMetadataSnapshot(target.GID, target.Token)
	if !ok {
		return nil
	}
	for _, ancestor := range lineageAncestors(snapshot, target) {
		rootGID, rootToken, ok := s.Store.RootIdentity(ancestor.GID, ancestor.Token)
		if !ok {
			continue
		}
		if rootGID == target.GID && strings.EqualFold(rootToken, target.Token) {
			// Same shelf: version activation already handles its own identities.
			continue
		}
		marked, err := s.Store.MarkSuperseded(rootGID, rootToken, target)
		if err != nil {
			return err
		}
		if !marked {
			continue
		}
		if s.Progression != nil {
			if err = s.Progression.Observe(ancestor.GID, ancestor.Token, target.GID, target.Token); err != nil {
				return err
			}
		}
		return nil
	}
	return nil
}

// lineageAncestors returns local lookup candidates in strength order: gdata's
// parent (the direct predecessor) first, then the first gallery of the chain.
func lineageAncestors(snapshot map[string]any, target eh.GalleryRef) []eh.GalleryRef {
	candidates := []eh.GalleryRef{
		{GID: gidInt(snapshot["parent_gid"]), Token: strings.ToLower(toString(snapshot["parent_key"]))},
		{GID: gidInt(snapshot["first_gid"]), Token: strings.ToLower(toString(snapshot["first_key"]))},
	}
	seen := make(map[eh.GalleryRef]bool, len(candidates))
	out := make([]eh.GalleryRef, 0, len(candidates))
	for _, ref := range candidates {
		if ref.GID <= 0 || ref.Token == "" {
			continue
		}
		if ref.GID == target.GID && ref.Token == target.Token {
			continue
		}
		if seen[ref] {
			continue
		}
		seen[ref] = true
		out = append(out, ref)
	}
	return out
}

// absorbSubscriptionLineage carries a favorited work's reading position over to
// a version discovered by a subscription scan. The archive ingest hook does the
// same for downloaded payloads; this path covers galleries that are only read
// online, where nothing else would ever link the two identities.
func (s *Server) absorbSubscriptionLineage(target eh.GalleryRef, ancestors []eh.GalleryRef) {
	if s == nil || s.Progression == nil || target.GID <= 0 || target.Token == "" {
		return
	}
	for _, ancestor := range ancestors {
		if ancestor.GID <= 0 || ancestor.Token == "" || ancestor == target {
			continue
		}
		if err := s.Progression.Observe(ancestor.GID, ancestor.Token, target.GID, target.Token); err != nil && s.Logger != nil {
			s.Logger.Printf("subscription lineage: progression %d/%s -> %d/%s not absorbed: %v", ancestor.GID, ancestor.Token, target.GID, target.Token, err)
			continue
		}
		if s.Store == nil {
			continue
		}
		rootGID, rootToken, ok := s.Store.RootIdentity(ancestor.GID, ancestor.Token)
		if !ok {
			continue
		}
		if _, err := s.Store.MarkSuperseded(rootGID, rootToken, target); err != nil && s.Logger != nil {
			s.Logger.Printf("subscription lineage: archive %d/%s not marked superseded: %v", rootGID, rootToken, err)
		}
	}
}
