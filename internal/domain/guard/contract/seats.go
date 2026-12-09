package contract

import "math"

// Seats is a team's seats under limit, R4's share rule: floor(share ×
// limit), and at least one, so a team is never shut out by rounding.
func Seats(share float64, limit int) int {
	return max(1, int(math.Floor(share*float64(limit)+1e-9)))
}
