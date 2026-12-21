package server

import (
	"net/http"
	"regexp"
	"strconv"

	"github.com/BillWGong/mypage/backend/internal/avatars"
	"github.com/BillWGong/mypage/backend/internal/gravatar"
)

var visitorAccountIDPattern = regexp.MustCompile(`^v_[0-9a-f]{24}$`)

func validVisitorAccountID(id string) bool {
	return visitorAccountIDPattern.MatchString(id)
}

func gravatarDefaultSVG(name string) []byte {
	return gravatar.DefaultAvatarSVG(name)
}

func ownerAvatarBytes(size string) []byte {
	if size == "304" {
		return avatars.Owner304
	}
	return avatars.Owner152
}

func writeSVGAvatar(w http.ResponseWriter, data []byte, maxAge int) {
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	if maxAge > 0 {
		w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(maxAge))
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
