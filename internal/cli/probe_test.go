package cli

import "testing"

func TestStreamQuarterTurn(t *testing.T) {
	type sd = struct {
		Rotation float64 `json:"rotation"`
	}
	cases := []struct {
		name string
		side []sd
		tag  string
		want bool
	}{
		{"display matrix -90", []sd{{Rotation: -90}}, "", true},
		{"display matrix 90", []sd{{Rotation: 90}}, "", true},
		{"display matrix 270", []sd{{Rotation: 270}}, "", true},
		{"display matrix 180", []sd{{Rotation: 180}}, "", false},
		{"display matrix 0", []sd{{Rotation: 0}}, "", false},
		{"legacy tag 90", nil, "90", true},
		{"legacy tag -270", nil, "-270", true},
		{"legacy tag 180", nil, "180", false},
		{"no rotation", nil, "", false},
	}
	for _, tc := range cases {
		if got := streamQuarterTurn(tc.side, tc.tag); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
