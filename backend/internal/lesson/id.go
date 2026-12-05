package lesson

import (
	"crypto/rand"
	"encoding/hex"
)

// newID returns a 4-byte random hex suffix prefixed by the given tag, e.g.
// "blk_1c2d3e4f". Collisions are statistically negligible; callers that need
// guaranteed uniqueness (assets) verify against the existing set.
func newID(tag string) string {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic(err) // crypto/rand failure is unrecoverable for ID generation
	}
	return tag + "_" + hex.EncodeToString(buf[:])
}

// NewSectionID returns a fresh, course-unique section id.
func NewSectionID() string { return newID("sec") }

// NewBlockID returns a fresh, course-unique block id.
func NewBlockID() string { return newID("blk") }

// NewAssetID returns a fresh, course-unique asset id (no extension).
func NewAssetID() string { return newID("a") }
