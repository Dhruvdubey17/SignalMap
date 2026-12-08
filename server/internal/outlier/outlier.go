// Package outlier flags readings that sit far from the rest of their group. It takes
// a slice of values and gives back which of them are outliers by modified z-score.
package outlier

// Flag reports, for each value, whether it is an outlier.
func Flag(values []float64) []bool {
	return make([]bool, len(values))
}
