package usecase

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"biblio-oggetto/internal/domain"
)

const testDifficulty = 8

func newTestChallenges(t *testing.T, ttl time.Duration) *Challenges {
	t.Helper()
	challenges, err := NewChallenges(testDifficulty, ttl)
	if err != nil {
		t.Fatalf("NewChallenges: %v", err)
	}
	return challenges
}

// issueSolved returns a challenge with a right and a wrong solution.
func issueSolved(t *testing.T, challenges *Challenges) (challenge, right, wrong string) {
	t.Helper()
	challenge, difficulty, err := challenges.Issue()
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}
	if difficulty != testDifficulty {
		t.Fatalf("difficulty = %d, want %d", difficulty, testDifficulty)
	}
	for n := 0; right == "" || wrong == ""; n++ {
		solution := strconv.Itoa(n)
		if solves(challenge, solution, difficulty) {
			right = solution
		} else {
			wrong = solution
		}
	}
	return challenge, right, wrong
}

func TestChallengeIsRedeemedOnce(t *testing.T) {
	challenges := newTestChallenges(t, time.Minute)
	challenge, right, wrong := issueSolved(t, challenges)

	if err := challenges.Redeem(challenge, wrong); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("wrong solution error = %v, want ErrInvalid", err)
	}
	if err := challenges.Redeem(challenge, right); err != nil {
		t.Fatalf("Redeem: %v", err)
	}
	if err := challenges.Redeem(challenge, right); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("replay error = %v, want ErrInvalid", err)
	}
}

func TestChallengeRejectsForgeries(t *testing.T) {
	challenges := newTestChallenges(t, time.Minute)
	challenge, right, _ := issueSolved(t, challenges)
	foreign, foreignRight, _ := issueSolved(t, newTestChallenges(t, time.Minute))

	for name, attempt := range map[string][2]string{
		"empty":           {"", ""},
		"no signature":    {"abc", "1"},
		"extended expiry": {"9" + challenge, right},
		"other process":   {foreign, foreignRight},
		"long solution":   {challenge, strings.Repeat("1", maxSolutionLength+1)},
	} {
		if err := challenges.Redeem(attempt[0], attempt[1]); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("%s: error = %v, want ErrInvalid", name, err)
		}
	}
}

func TestChallengeExpires(t *testing.T) {
	challenges := newTestChallenges(t, -time.Minute)
	challenge, right, _ := issueSolved(t, challenges)
	err := challenges.Redeem(challenge, right)
	if !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired challenge error = %v, want expiry ErrInvalid", err)
	}
}

func TestChallengeForgetsExpiredRedemptions(t *testing.T) {
	challenges := newTestChallenges(t, time.Minute)
	challenges.redeemed["old"] = time.Now().Add(-time.Second)
	challenge, right, _ := issueSolved(t, challenges)
	if err := challenges.Redeem(challenge, right); err != nil {
		t.Fatalf("Redeem: %v", err)
	}
	if _, kept := challenges.redeemed["old"]; kept || len(challenges.redeemed) != 1 {
		t.Fatalf("redeemed = %v, want only the new challenge", challenges.redeemed)
	}
}
