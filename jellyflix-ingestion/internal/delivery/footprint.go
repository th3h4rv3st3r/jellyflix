package delivery

import "fmt"

// ValidateFootprint enforces a bounded growth policy for the hot playback asset.
func ValidateFootprint(inputBytes, outputBytes int64, maxGrowthPct int) error {
	if inputBytes <= 0 || outputBytes <= 0 {
		return nil
	}
	if maxGrowthPct < 0 {
		maxGrowthPct = 0
	}

	allowedBytes := inputBytes + (inputBytes*int64(maxGrowthPct))/100
	if outputBytes <= allowedBytes {
		return nil
	}

	actualGrowthPct := ((outputBytes - inputBytes) * 100) / inputBytes
	return fmt.Errorf(
		"output footprint exceeded profile budget: input=%d output=%d allowed=%d actual_growth_pct=%d max_growth_pct=%d",
		inputBytes,
		outputBytes,
		allowedBytes,
		actualGrowthPct,
		maxGrowthPct,
	)
}
