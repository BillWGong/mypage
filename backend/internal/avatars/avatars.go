// Package avatars embeds the site owner's existing avatar assets so the API can
// serve them without depending on external hosts.
package avatars

import _ "embed"

//go:embed avatar-152.jpg
var Owner152 []byte

//go:embed avatar-304.jpg
var Owner304 []byte
