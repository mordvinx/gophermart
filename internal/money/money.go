// Package money converts loyalty point amounts to integer hundredths.
package money

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
)

// Cents converts a decimal JSON number to an exact number of hundredths.
func Cents(value json.Number) (int64, error) {
	amount, ok := new(big.Rat).SetString(string(value))
	if !ok {
		return 0, errors.New("invalid amount")
	}
	amount.Mul(amount, big.NewRat(100, 1))
	if !amount.IsInt() || !amount.Num().IsInt64() || amount.Sign() < 0 {
		return 0, errors.New("amount must be non-negative with at most two decimal places")
	}
	return amount.Num().Int64(), nil
}

// Points formats a non-negative number of hundredths exactly as a JSON number.
func Points(cents int64) json.Number {
	return json.Number(fmt.Sprintf("%d.%02d", cents/100, cents%100))
}

// TotalPoints formats a non-negative total in hundredths without an integer size limit.
func TotalPoints(cents *big.Int) json.Number {
	whole, fraction := new(big.Int), new(big.Int)
	whole.QuoRem(cents, big.NewInt(100), fraction)
	return json.Number(fmt.Sprintf("%s.%02d", whole, fraction.Int64()))
}
