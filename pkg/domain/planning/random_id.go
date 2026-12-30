package planning

import (
	"crypto/rand"
	"encoding/hex"
)

func randomID(prefix string) string {
	var b [4]byte
	_, _ = rand.Read(b[:]) // never fails
	return prefix + hex.EncodeToString(b[:])
}
