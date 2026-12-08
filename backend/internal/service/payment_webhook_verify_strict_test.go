//go:build unit

package service

import "testing"

func TestEasyPayStrictUpstreamVerify(t *testing.T) {
	cases := []struct {
		name string
		cfg  map[string]string
		want bool
	}{
		{"nil config defaults to strict", nil, true},
		{"missing key defaults to strict", map[string]string{"pid": "1000"}, true},
		{"true is strict", map[string]string{"strictUpstreamVerify": "true"}, true},
		{"TRUE is strict", map[string]string{"strictUpstreamVerify": "TRUE"}, true},
		{"1 is strict", map[string]string{"strictUpstreamVerify": "1"}, true},
		{"yes is strict", map[string]string{"strictUpstreamVerify": "yes"}, true},
		{"on is strict", map[string]string{"strictUpstreamVerify": "on"}, true},
		{"padded true is strict", map[string]string{"strictUpstreamVerify": "  true  "}, true},
		{"false explicitly keeps fail-open", map[string]string{"strictUpstreamVerify": "false"}, false},
		{"zero explicitly keeps fail-open", map[string]string{"strictUpstreamVerify": "0"}, false},
		{"no explicitly keeps fail-open", map[string]string{"strictUpstreamVerify": "no"}, false},
		{"off explicitly keeps fail-open", map[string]string{"strictUpstreamVerify": "off"}, false},
		{"padded false explicitly keeps fail-open", map[string]string{"strictUpstreamVerify": "  FALSE  "}, false},
		{"empty defaults to strict", map[string]string{"strictUpstreamVerify": ""}, true},
		{"garbage defaults to strict", map[string]string{"strictUpstreamVerify": "maybe"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := easyPayStrictUpstreamVerify(tc.cfg); got != tc.want {
				t.Fatalf("easyPayStrictUpstreamVerify(%v) = %v, want %v", tc.cfg, got, tc.want)
			}
		})
	}
}
