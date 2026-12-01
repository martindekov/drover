package marker

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func sample() Marker {
	return Marker{
		Chain:    "afc39dbc0171",
		Origin:   "org/repo-a@9f2c1e7",
		Ref:      "v1.2.1",
		Hop:      "org/repo-b@release-1.x",
		Includes: []string{},
		Attempt:  1,
	}
}

func TestChainIDGolden(t *testing.T) {
	tests := []struct{ repo, comp, sha, want string }{
		{"org/repo-a", "component-a", "9f2c1e7", "afc39dbc0171"},
		{"org/repo-a", "component-a", "9f2c1e8", "e4789d38e872"},
		{"org/repo-a", "component-b", "9f2c1e7", "11323aec9dc9"},
		{"org/repo-b", "component-a", "9f2c1e7", "d6d7db01de31"},
	}
	seen := map[string]bool{}
	for _, tt := range tests {
		got := ChainID(tt.repo, tt.comp, tt.sha)
		if got != tt.want {
			t.Errorf("ChainID(%s,%s,%s) = %s, want %s", tt.repo, tt.comp, tt.sha, got, tt.want)
		}
		if again := ChainID(tt.repo, tt.comp, tt.sha); again != got {
			t.Errorf("not deterministic: %s vs %s", got, again)
		}
		if seen[got] {
			t.Errorf("collision on %s", got)
		}
		seen[got] = true
		if !chainRe.MatchString(got) {
			t.Errorf("chain ID %q not 12 lowercase hex", got)
		}
	}
}

func TestEncodeGolden(t *testing.T) {
	const want = `<!-- drover: {"v":1,"chain":"afc39dbc0171","origin":"org/repo-a@9f2c1e7","ref":"v1.2.1","hop":"org/repo-b@release-1.x","includes":[],"attempt":1} -->`
	if got := sample().Encode(); got != want {
		t.Errorf("Encode =\n%s\nwant\n%s", got, want)
	}
	m := sample()
	m.Includes = nil
	if got := m.Encode(); got != want {
		t.Errorf("nil includes should encode as []: %s", got)
	}
}

func TestRoundTrip(t *testing.T) {
	m := sample()
	m.Includes = []string{"e4789d38e872"}
	m.Attempt = 2
	m.Component = "component-a"
	m.Ref = `weird "ref" --> <b>&`
	got, err := Decode(m.Encode())
	if err != nil {
		t.Fatal(err)
	}
	m.V = Version
	if !reflect.DeepEqual(*got, m) {
		t.Errorf("round trip:\n got %+v\nwant %+v", *got, m)
	}
	if strings.Count(m.Encode(), "-->") != 1 {
		t.Error("payload must not contain a raw -->")
	}
}

func TestDecodeSurroundingText(t *testing.T) {
	enc := sample().Encode()
	for name, body := range map[string]string{
		"plain":     enc,
		"around":    "Bump chart.\n\nDetails here.\n\n" + enc + "\n",
		"crlf":      "Bump chart.\r\n\r\n" + enc + "\r\n",
		"multiline": "text\n<!-- drover:\n{\"v\":1,\"chain\":\"afc39dbc0171\",\n\"origin\":\"org/repo-a@9f2c1e7\",\"hop\":\"org/repo-b@master\",\"attempt\":3}\n-->\n",
	} {
		t.Run(name, func(t *testing.T) {
			m, err := Decode(body)
			if err != nil {
				t.Fatal(err)
			}
			if m.Chain != "afc39dbc0171" {
				t.Errorf("chain = %q", m.Chain)
			}
		})
	}
}

func TestDecodeErrors(t *testing.T) {
	good := sample().Encode()
	tests := []struct {
		name string
		body string
		want error
	}{
		{"empty", "", ErrNone},
		{"other comment", "<!-- hello -->", ErrNone},
		{"two markers", good + "\n" + good, ErrMultiple},
		{"unterminated", `<!-- drover: {"v":1`, ErrMalformed},
		{"not json", "<!-- drover: {nope} -->", ErrMalformed},
		{"not object", "<!-- drover: [1] -->", ErrMalformed},
		{"unknown version", strings.Replace(good, `"v":1`, `"v":2`, 1), ErrUnknownVersion},
		{"missing version", strings.Replace(good, `"v":1,`, ``, 1), ErrUnknownVersion},
		{"bad chain", strings.Replace(good, "afc39dbc0171", "XYZ", 1), ErrMalformed},
		{"bad origin", strings.Replace(good, "org/repo-a@9f2c1e7", "org/repo-a", 1), ErrMalformed},
		{"zero attempt", strings.Replace(good, `"attempt":1`, `"attempt":0`, 1), ErrMalformed},
		{"bad include", strings.Replace(good, `"includes":[]`, `"includes":["x"]`, 1), ErrMalformed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := Decode(tt.body)
			if !errors.Is(err, tt.want) || m != nil {
				t.Fatalf("Decode = %v, %v; want error %v", m, err, tt.want)
			}
		})
	}
}

func TestDecodeUnknownFieldsTolerated(t *testing.T) {
	body := strings.Replace(sample().Encode(), `"attempt":1`, `"attempt":1,"train":"t1","aaa":true`, 1)
	m, err := Decode(body)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m.Unknown, []string{"aaa", "train"}) {
		t.Errorf("Unknown = %v", m.Unknown)
	}
}

func TestSplitHelpers(t *testing.T) {
	m := sample()
	if r, s := m.OriginRepoSHA(); r != "org/repo-a" || s != "9f2c1e7" {
		t.Errorf("origin = %s %s", r, s)
	}
	if r, b := m.HopRepoBranch(); r != "org/repo-b" || b != "release-1.x" {
		t.Errorf("hop = %s %s", r, b)
	}
}

func TestBranchName(t *testing.T) {
	tests := []struct{ target, want string }{
		{"master", "drover/afc39dbc0171/master"},
		{"release-1.x", "drover/afc39dbc0171/release-1.x"},
		{"release/1.x", "drover/afc39dbc0171/release%2F1.x"},
		{"100%/odd", "drover/afc39dbc0171/100%25%2Fodd"},
	}
	for _, tt := range tests {
		got := BranchName("afc39dbc0171", tt.target)
		if got != tt.want {
			t.Errorf("BranchName(%q) = %q, want %q", tt.target, got, tt.want)
		}
		chain, target, ok := ParseBranchName(got)
		if !ok || chain != "afc39dbc0171" || target != tt.target {
			t.Errorf("ParseBranchName(%q) = %q %q %v", got, chain, target, ok)
		}
	}
	for _, bad := range []string{"master", "drover/x/master", "drover/afc39dbc0171", "drover/afc39dbc0171/a/b", "feature/afc39dbc0171/m"} {
		if _, _, ok := ParseBranchName(bad); ok {
			t.Errorf("ParseBranchName(%q) should fail", bad)
		}
	}
}
