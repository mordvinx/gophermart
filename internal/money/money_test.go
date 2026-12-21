package money

import (
	"encoding/json"
	"testing"
)

func TestCents(t *testing.T) {
	for _, tc := range []struct {
		value json.Number
		want  int64
		valid bool
	}{
		{"729.98", 72998, true},
		{"500", 50000, true},
		{"0.01", 1, true},
		{"1e-2", 1, true},
		{"0.001", 0, false},
		{"-1", 0, false},
		{"invalid", 0, false},
		{"92233720368547759", 0, false},
	} {
		got, err := Cents(tc.value)
		if got != tc.want || (err == nil) != tc.valid {
			t.Errorf("Cents(%q) = %d, %v; want %d, valid=%t", tc.value, got, err, tc.want, tc.valid)
		}
	}
}
