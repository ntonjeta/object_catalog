package usecase

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math/bits"
	"strconv"
	"strings"
	"sync"
	"time"

	"biblio-oggetto/internal/domain"
)

// maxSolutionLength bounds the bytes hashed for an untrusted solution.
const maxSolutionLength = 20

// Challenges issues and redeems proof-of-work challenges that make automated
// submissions expensive. Issued challenges are signed instead of stored, so
// requesting them costs no memory; only redeemed ones are remembered, until
// they expire, to keep each single use.
type Challenges struct {
	secret     []byte
	difficulty int
	ttl        time.Duration

	mu       sync.Mutex
	redeemed map[string]time.Time
}

// NewChallenges signs with a random per-process key: challenges outstanding at
// a restart become invalid. Difficulty is the number of leading zero bits a
// solution hash must have.
func NewChallenges(difficulty int, ttl time.Duration) (*Challenges, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("generate challenge key: %w", err)
	}
	return &Challenges{
		secret:     secret,
		difficulty: difficulty,
		ttl:        ttl,
		redeemed:   make(map[string]time.Time),
	}, nil
}

// Issue returns a new challenge and the difficulty its solution must meet.
func (c *Challenges) Issue() (challenge string, difficulty int, err error) {
	nonce, err := domain.NewID()
	if err != nil {
		return "", 0, fmt.Errorf("generate challenge: %w", err)
	}
	payload := strconv.FormatInt(time.Now().Add(c.ttl).Unix(), 10) + "." + nonce
	slog.Debug("proposal challenge issued", "difficulty", c.difficulty, "ttl", c.ttl)
	return payload + "." + c.sign(payload), c.difficulty, nil
}

// Redeem accepts a challenge once, when it was issued by this process, has not
// expired, and SHA-256(challenge + "." + solution) meets the difficulty.
func (c *Challenges) Redeem(challenge, solution string) error {
	separator := strings.LastIndexByte(challenge, '.')
	if separator < 0 || !hmac.Equal([]byte(challenge[separator+1:]), []byte(c.sign(challenge[:separator]))) {
		slog.Debug("proposal challenge rejected", "reason", "missing or invalid signature")
		return fmt.Errorf("%w: challenge is missing or invalid", domain.ErrInvalid)
	}
	// The signature matched, so the payload has the shape Issue gave it.
	expiry, _, _ := strings.Cut(challenge, ".")
	seconds, err := strconv.ParseInt(expiry, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: challenge is missing or invalid", domain.ErrInvalid)
	}
	now := time.Now()
	expiresAt := time.Unix(seconds, 0)
	if !expiresAt.After(now) {
		slog.Debug("proposal challenge rejected", "reason", "expired")
		return fmt.Errorf("%w: challenge has expired", domain.ErrInvalid)
	}
	if len(solution) > maxSolutionLength || !solves(challenge, solution, c.difficulty) {
		slog.Debug("proposal challenge rejected", "reason", "wrong solution")
		return fmt.Errorf("%w: challenge solution is wrong", domain.ErrInvalid)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	for used, until := range c.redeemed {
		if !until.After(now) {
			delete(c.redeemed, used)
		}
	}
	if _, used := c.redeemed[challenge]; used {
		slog.Debug("proposal challenge rejected", "reason", "already used")
		return fmt.Errorf("%w: challenge was already used", domain.ErrInvalid)
	}
	c.redeemed[challenge] = expiresAt
	slog.Debug("proposal challenge redeemed", "redeemed_count", len(c.redeemed))
	return nil
}

func (c *Challenges) sign(payload string) string {
	mac := hmac.New(sha256.New, c.secret)
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func solves(challenge, solution string, difficulty int) bool {
	sum := sha256.Sum256([]byte(challenge + "." + solution))
	zeros := 0
	for _, b := range sum {
		zeros += bits.LeadingZeros8(b)
		if b != 0 {
			break
		}
	}
	return zeros >= difficulty
}
