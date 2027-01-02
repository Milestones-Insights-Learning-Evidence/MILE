package authz

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// FormatID returns the usual form of a UUID, or nothing for none.
func FormatID(id ID) string {
	if id == (ID{}) {
		return ""
	}
	h := hex.EncodeToString(id[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[:8], h[8:12], h[12:16], h[16:20], h[20:])
}

// ParseID reads that form. The zero ID is refused, because it means "none".
func ParseID(text string) (ID, bool) {
	raw, err := hex.DecodeString(strings.ReplaceAll(text, "-", ""))
	if err != nil || len(raw) != len(ID{}) {
		return ID{}, false
	}
	id := ID(raw)
	if FormatID(id) != strings.ToLower(text) { // dashes in other places, or the zero ID
		return ID{}, false
	}
	return id, true
}
