package service

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math"
	"strconv"
)

// The cursor carries only ranking state, never the query or authorized base IDs.
type searchCursor struct {
	fallback bool
	score    float64
	chunkID  uint64
}

func (c searchCursor) encode() string {
	var buf [17]byte
	if c.fallback {
		buf[0] = 1
	}
	binary.BigEndian.PutUint64(buf[1:9], math.Float64bits(c.score))
	binary.BigEndian.PutUint64(buf[9:], c.chunkID)
	return base64.RawURLEncoding.EncodeToString(buf[:])
}

func decodeSearchCursor(token string) (searchCursor, error) {
	if token == "" {
		return searchCursor{}, nil
	}
	invalid := errors.New("invalid search cursor")
	var buf [17]byte
	if len(token) != base64.RawURLEncoding.EncodedLen(len(buf)) {
		return searchCursor{}, invalid
	}
	n, err := base64.RawURLEncoding.Strict().Decode(buf[:], []byte(token))
	if err != nil || n != len(buf) || buf[0] > 1 {
		return searchCursor{}, invalid
	}
	c := searchCursor{
		fallback: buf[0] == 1,
		score:    math.Float64frombits(binary.BigEndian.Uint64(buf[1:9])),
		chunkID:  binary.BigEndian.Uint64(buf[9:]),
	}
	if c.chunkID == 0 || math.IsNaN(c.score) || math.IsInf(c.score, 0) {
		return searchCursor{}, invalid
	}
	return c, nil
}

// Bleve's SortScore.Value is the literal "_score", not the numeric sort key.
func searchAfter(score float64, id string) []string {
	return []string{strconv.FormatFloat(score, 'g', -1, 64), id}
}
