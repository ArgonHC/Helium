package updates

import "testing"

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v1.0.0", "v1.0.0", 0},
		{"v1.2.0", "v1.1.9", 1},
		{"v1.10.0", "v1.9.0", 1},
		{"1.0.0", "v1.0.0-rc.1", 1},
		{"v1.0.0-rc.2", "v1.0.0-rc.10", -1},
		{"v1.0.0-alpha", "v1.0.0-alpha.1", -1},
		{"v1.0.0-alpha.beta", "v1.0.0-alpha.1", 1},
		{"v0.9.9", "v1.0.0", -1},
		{"v1.0.0+build.5", "v1.0.0", 0},
	}
	for _, c := range cases {
		got, err := Compare(c.a, c.b)
		if err != nil {
			t.Fatalf("%s vs %s: %v", c.a, c.b, err)
		}
		if (got > 0) != (c.want > 0) || (got < 0) != (c.want < 0) {
			t.Errorf("Compare(%s, %s) = %d, want sign %d", c.a, c.b, got, c.want)
		}
	}
	if _, err := Compare("latest", "v1.0.0"); err == nil {
		t.Fatal("invalid version accepted")
	}
	if !Newer("v0.2.0", "v0.1.0") || Newer("v0.1.0", "v0.1.0") || Newer("garbage", "v0.1.0") {
		t.Fatal("Newer is wrong")
	}
}
