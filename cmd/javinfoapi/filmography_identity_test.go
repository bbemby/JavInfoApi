package main

import "testing"

func TestFilmographyNumberOverlap(t *testing.T) {
	cases := []struct {
		name       string
		anchor     []string
		candidate  []string
		wantShared int
		wantRatio  float64
	}{
		{"empty anchor", nil, []string{"A"}, 0, 0},
		{"empty candidate", []string{"A"}, nil, 0, 0},
		{"full subset", []string{"A", "B", "C", "D"}, []string{"a", "b"}, 2, 1.0}, // case-insensitive, ratio over smaller
		{"half", []string{"A", "B", "C", "D"}, []string{"A", "B", "X", "Y"}, 2, 0.5},
		{"none", []string{"A", "B"}, []string{"X", "Y"}, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			shared, ratio := filmographyNumberOverlap(numberSet(tc.anchor), numberSet(tc.candidate))
			if shared != tc.wantShared || ratio != tc.wantRatio {
				t.Fatalf("overlap = (%d, %.3f), want (%d, %.3f)", shared, ratio, tc.wantShared, tc.wantRatio)
			}
		})
	}
}

func TestFilmographyIdentityVerified(t *testing.T) {
	if filmographyIdentityVerified(0, 5, 1.0) {
		t.Fatal("no anchor must never verify")
	}
	if filmographyIdentityVerified(10, 2, 1.0) {
		t.Fatal("fewer than min shared works must not verify")
	}
	if filmographyIdentityVerified(10, 5, 0.2) {
		t.Fatal("below min ratio must not verify")
	}
	if !filmographyIdentityVerified(10, 3, 0.30) {
		t.Fatal("min shared + min ratio should verify")
	}
}
