package report

import "math"

// z is the standard normal quantile of a two-sided 95% interval.
const z = 1.96

// wilson returns the 95% Wilson score interval of a solve rate: solved successes in attempts trials,
// with z = 1.96. With no attempts it returns the whole range, 0 to 1.
//
//	center = (p + z²/2n) / (1 + z²/n)
//	half   = z·√(p(1−p)/n + z²/4n²) / (1 + z²/n)
//
// No product here is added straight to another term, so no platform can fuse one into a multiply-add
// and change the last bit: the page must come out the same, byte for byte, on every platform.
func wilson(solved, attempts int) (low, high float64) {
	if attempts <= 0 {
		return 0, 1
	}
	n := float64(attempts)
	p := float64(solved) / n
	z2 := float64(z * z)
	denom := 1 + z2/n
	center := (p + z2/(2*n)) / denom
	half := z * math.Sqrt(p*(1-p)/n+z2/(4*n*n)) / denom
	low, high = center-half, center+half
	// At the ends the bound is exact, and rounding must not push it past 0 or 1 (nor print "-0.0").
	if solved <= 0 || low < 0 {
		low = 0
	}
	if solved >= attempts || high > 1 {
		high = 1
	}
	return low, high
}
