package version

import "testing"

func TestDisplay(t *testing.T) {
	orig := Tag
	t.Cleanup(func() { Tag = orig })

	tests := []struct {
		name string
		tag  string
		want string
	}{
		{name: "default fallback", tag: "", want: "v1.0.5"},
		{name: "whitespace fallback", tag: "   ", want: "v1.0.5"},
		{name: "lowercase v tag", tag: "v1.2.3", want: "v1.2.3"},
		{name: "uppercase V tag", tag: "V1.2.3", want: "v1.2.3"},
		{name: "without v prefix", tag: "1.2.3", want: "v1.2.3"},
		{name: "trimmed tag", tag: "  v2.0.1\n", want: "v2.0.1"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			Tag = tc.tag
			if got := Display(); got != tc.want {
				t.Fatalf("Display() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "empty", raw: "", want: ""},
		{name: "whitespace", raw: " \t\n ", want: ""},
		{name: "lowercase v", raw: "v1.0.4", want: "v1.0.4"},
		{name: "uppercase V", raw: "V1.0.4", want: "v1.0.4"},
		{name: "no prefix", raw: "1.0.4", want: "v1.0.4"},
		{name: "trimmed", raw: "  V2.3.4 \n", want: "v2.3.4"},
		{name: "double v strips single char", raw: "vv1.0.4", want: "vv1.0.4"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Normalize(tc.raw); got != tc.want {
				t.Fatalf("Normalize(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestDisplayRespectsCurrentTag(t *testing.T) {
	want := Tag
	if want == "" {
		want = defaultTag
	}
	if got := Display(); got != want {
		t.Fatalf("Display() with Tag=%q = %q, want %q", Tag, got, want)
	}
}
