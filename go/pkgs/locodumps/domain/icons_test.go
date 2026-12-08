package domain

import "testing"

func TestBigFredIconsMatchCatalogue(t *testing.T) {
	icons := BigFredIcons()
	if len(icons) != 69 {
		t.Fatalf("catalogue length %d", len(icons))
	}
	if icons[0] != IconUnspecified || !IsBigFredIcon("horn_high") || IsBigFredIcon("z21") || IsBigFredIcon("unknown-func") {
		t.Fatalf("catalogue bounds %+v", icons[:1])
	}
	seen := map[Icon]struct{}{}
	for _, icon := range icons {
		if _, ok := seen[icon]; ok {
			t.Fatalf("duplicate %s", icon)
		}
		seen[icon] = struct{}{}
	}
	for _, table := range []map[string]Icon{iconFromZ21, iconFromPIKO} {
		for src, icon := range table {
			if !IsBigFredIcon(string(icon)) {
				t.Fatalf("%s maps to unknown %s", src, icon)
			}
		}
	}
}

func TestToBigFredIcon(t *testing.T) {
	cases := []struct {
		src  string
		want Icon
	}{
		{"horn_high", "horn_high"},
		{"horn_low", "horn_low"},
		{"light", "light"},
		{"mute", "mute_sounds"},
		{"louder", "volume_up"},
		{"quiter", "volume_down"},
		{"empty", IconUnspecified},
		{"forward_take_power", "pantograph"},
		{"curve_sound", "wheel_squeal"},
		{"hump_gear", "shunting_mode"},
		{"8", "horn_high"},
		{"13", "pantograph"},
		{"16", "speaker"},
		{"23", "wheel_squeal"},
		{"65", "mute_sounds"},
		{"0", IconUnspecified},
		{"", IconUnspecified},
		{"not-an-icon", IconUnspecified},
		{"speaker", "speaker"},
	}
	for _, c := range cases {
		got := (LocoFunction{Icon: c.src}).ToBigFredIcon()
		if got != c.want {
			t.Errorf("%q -> %q, want %q", c.src, got, c.want)
		}
	}
}
