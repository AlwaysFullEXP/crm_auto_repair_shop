package main

import "math"

const (
	unitPieces = "pcs"
	unitLiters = "l"
)

func quantityScale(unit string) int64 {
	if unit == unitLiters {
		return 1000
	}
	return 1
}

func storageQuantity(quantity float64, unit string) (int64, bool) {
	if (unit != unitPieces && unit != unitLiters) || quantity < 0 || quantity > 1e9 || math.IsNaN(quantity) {
		return 0, false
	}
	scale := quantityScale(unit)
	stored := int64(math.Round(quantity * float64(scale)))
	return stored, float64(stored)/float64(scale) == quantity
}

func itemUnit(unit string) string {
	if unit == "" {
		return unitPieces
	}
	return unit
}
