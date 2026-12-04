package app

import (
	"regexp"
	"strings"

	"pandaopds/internal/eh"
)

var archiveVersionToken = regexp.MustCompile(`^[0-9a-fA-F]+$`)

func isArchiveUpdate(activeGID, targetGID int, targetToken string) bool {
	return targetGID > 0 && targetGID != activeGID && archiveVersionToken.MatchString(targetToken)
}

// archiveUpdateTarget reports the recorded successor of an archived shelf. The
// link is lineage evidence that can go stale, so it is ignored once the
// successor archive is gone.
func (s *Server) archiveUpdateTarget(gid int, token string) (eh.GalleryRef, bool) {
	activeGID, _ := s.Store.ResolveActive(gid, token)
	targetGID, targetToken := s.Store.CurrentUpdate(gid, token)
	if !isArchiveUpdate(activeGID, targetGID, targetToken) {
		return eh.GalleryRef{}, false
	}
	targetToken = strings.ToLower(targetToken)
	if s.Store.Get(targetGID, targetToken) == nil {
		return eh.GalleryRef{}, false
	}
	return eh.GalleryRef{GID: targetGID, Token: targetToken}, true
}
