package api

import "testing"

func TestBuildFTSQuery(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"cat", `"cat"*`},
		{"cyber-punk city", `"cyber-punk"* "city"*`},
		{`say "hi"`, `"say"* """hi"""*`},
	}
	for _, tc := range cases {
		if got := BuildFTSQuery(tc.in); got != tc.want {
			t.Errorf("BuildFTSQuery(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
