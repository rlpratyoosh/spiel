package game

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"math"
)

func RandomSeed() (int64, error) {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return 0, err
	}
	return int64(binary.BigEndian.Uint64(buf[:]) & math.MaxInt64), nil
}

func DailySeed(salt string, gameSlug string, playDateUTC string) int64 {
	mac := hmac.New(sha256.New, []byte(salt))
	mac.Write([]byte(gameSlug + ":" + playDateUTC))
	sum := mac.Sum(nil)
	return int64(binary.BigEndian.Uint64(sum[:8]) & math.MaxInt64)
}
