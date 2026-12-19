package report

import (
	"math"
	"testing"
)

// The expected values are worked out by hand from
//
//	center = (p + z²/2n) / (1 + z²/n)
//	half   = z·√(p(1−p)/n + z²/4n²) / (1 + z²/n)
//
// with z = 1.96, so z² = 3.8416.
func TestWilson(t *testing.T) {
	cases := []struct {
		solved, attempts int
		low, high        float64
	}{
		// 0/0: no attempts, so nothing is known: the whole range.
		{0, 0, 0, 1},
		// 0/10: p = 0, z²/n = 0.38416, denominator 1.38416.
		// center = (0 + 3.8416/20) / 1.38416 = 0.19208 / 1.38416 = 0.1387700.
		// half = 1.96·√(0 + 3.8416/400) / 1.38416 = 1.96·0.098 / 1.38416 = 0.1387700.
		// low = 0 (exactly; rounding must not make it negative), high = 0.38416 / 1.38416 = 0.2775402.
		{0, 10, 0, 0.27754017},
		// 5/10: p = 0.5, center = (0.5 + 0.19208) / 1.38416 = 0.5.
		// half = 1.96·√(0.025 + 0.009604) / 1.38416 = 1.96·0.1860215 / 1.38416 = 0.3646021 / 1.38416 = 0.2634104.
		// low = 0.2365896, high = 0.7634104.
		{5, 10, 0.23658959, 0.76341041},
		// 10/10: the mirror of 0/10: low = 1 − 0.2775402 = 0.7224598, high = 1 exactly.
		{10, 10, 0.72245983, 1},
		// 37/40: p = 0.925, z²/n = 0.09604, denominator 1.09604.
		// center = (0.925 + 3.8416/80) / 1.09604 = 0.97302 / 1.09604 = 0.8877596.
		// p(1−p)/n = 0.069375/40 = 0.001734375; z²/4n² = 3.8416/6400 = 0.00060025; sum 0.002334625.
		// half = 1.96·√0.002334625 / 1.09604 = 1.96·0.0483180 / 1.09604 = 0.0947032 / 1.09604 = 0.0864049.
		// low = 0.8013547, high = 0.9741644.
		{37, 40, 0.80135470, 0.97416444},
		// 1/4: p = 0.25, z²/n = 0.9604, denominator 1.9604.
		// center = (0.25 + 0.4802) / 1.9604 = 0.3724750.
		// half = 1.96·√(0.046875 + 0.060025) / 1.9604 = 1.96·0.3269557 / 1.9604 = 0.3268889.
		// low = 0.0455861, high = 0.6993639.
		{1, 4, 0.04558606, 0.69936395},
	}
	for _, c := range cases {
		low, high := wilson(c.solved, c.attempts)
		if math.Abs(low-c.low) > 2e-7 || math.Abs(high-c.high) > 2e-7 {
			t.Errorf("wilson(%d, %d) = %.8f, %.8f; want %.8f, %.8f", c.solved, c.attempts, low, high, c.low, c.high)
		}
	}
}

func TestWilsonEnds(t *testing.T) {
	for n := 1; n <= 200; n++ {
		low, high := wilson(0, n)
		if low != 0 || high <= 0 || high >= 1 {
			t.Errorf("wilson(0, %d) = %v, %v; want 0 and a bound inside (0, 1)", n, low, high)
		}
		low, high = wilson(n, n)
		if high != 1 || low <= 0 || low >= 1 {
			t.Errorf("wilson(%d, %d) = %v, %v; want a bound inside (0, 1) and 1", n, n, low, high)
		}
		for k := 0; k <= n; k++ {
			low, high := wilson(k, n)
			p := float64(k) / float64(n)
			if low < 0 || high > 1 || low > p || high < p {
				t.Errorf("wilson(%d, %d) = %v, %v; want 0 <= low <= %v <= high <= 1", k, n, low, high, p)
			}
			// The interval of k/n mirrors that of (n−k)/n.
			mlow, mhigh := wilson(n-k, n)
			if math.Abs(low-(1-mhigh)) > 1e-12 || math.Abs(high-(1-mlow)) > 1e-12 {
				t.Errorf("wilson(%d, %d) = %v, %v does not mirror wilson(%d, %d) = %v, %v", k, n, low, high, n-k, n, mlow, mhigh)
			}
		}
	}
}

func TestWilsonPrinted(t *testing.T) {
	// The printed interval of 0/10 must not read "-0.0".
	low, high := wilson(0, 10)
	if got := interval(low, high); got != "0.0–27.8%" {
		t.Errorf("interval of 0/10 = %q, want %q", got, "0.0–27.8%")
	}
	low, high = wilson(37, 40)
	if got := interval(low, high); got != "80.1–97.4%" {
		t.Errorf("interval of 37/40 = %q, want %q", got, "80.1–97.4%")
	}
}
