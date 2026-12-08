// Package dcclocoexport reads and writes DCC Loco Export (DLE) files.
//
// A DLE file is an uncompressed tar archive. metadata.json is the first entry.
// icon-small.png follows when the locomotive has a picture. The format is
// specified in SPEC.md.
package dcclocoexport

import "errors"

const (
	formatVersion = 1
	metadataName  = "metadata.json"
	iconName      = "icon-small.png"

	maxMetadata = 1 << 20
	maxImage    = 32 << 20
)

var (
	// ErrMetadata is returned when metadata.json is missing or not valid version 1 JSON.
	ErrMetadata = errors.New("dcclocoexport: invalid metadata.json")
	// ErrImage is returned when icon-small.png is not a PNG within the size limit.
	ErrImage = errors.New("dcclocoexport: invalid icon-small.png")
)

var pngMagic = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
