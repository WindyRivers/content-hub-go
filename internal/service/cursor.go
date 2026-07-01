package service

import (
	"encoding/base64"
	"strconv"
)

// encodeCursor turns a numeric keyset position (a row id) into an opaque token.
// Base64 keeps the wire format opaque so clients treat it as a token rather than
// guessing/mutating the underlying id, which lets us change the cursor encoding
// later without breaking clients.
func encodeCursor(id uint) string {
	if id == 0 {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(id), 10)))
}

// decodeCursor parses an opaque cursor back into a row id. An empty string means
// "first page"; a malformed cursor decodes to 0 and is treated the same way
// rather than erroring, so a bad token simply restarts pagination.
func decodeCursor(cursor string) uint {
	if cursor == "" {
		return 0
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0
	}
	n, err := strconv.ParseUint(string(raw), 10, 64)
	if err != nil {
		return 0
	}
	return uint(n)
}

// clampLimit keeps page sizes within sane bounds.
func clampLimit(limit int) int {
	const (
		def = 20
		max = 100
	)
	if limit <= 0 {
		return def
	}
	if limit > max {
		return max
	}
	return limit
}
