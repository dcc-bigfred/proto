package domain

// Icon is a BigFred function-icon slug.
// The list matches bigfred/pkgs/bigfred/server/domain.FunctionIcons.
// unspecified is drawn as unknown-func; z21.svg is not a function icon.
type Icon string

// IconUnspecified is the BigFred slot used when the source has no icon
// or the source icon has no BigFred equivalent.
const IconUnspecified Icon = "unspecified"

// bigFredIcons is the closed catalogue, in the same order as the BigFred API.
var bigFredIcons = []Icon{
	IconUnspecified, "light", "engine", "sound", "horn_low", "horn_high", "coupler",
	"interior_light", "engine_room_light", "shunting_steps_light",
	"inspection_light", "undercarriage_light", "cab_light", "dashboard_light", "headlight", "roof_headlight",
	"red_lights", "vestibule_lights", "destination_board_lights",
	"door", "ticket_check", "smoke", "speaker", "whistle", "toilet", "compressor",
	"brake_sound", "coal_shoveling", "fan", "hand_brake", "injector",
	"mute_sounds", "radio_command", "shunting_mode", "valve", "wheels",
	"wipers", "sander", "pantograph",
	"volume_up", "volume_down", "heavy_load", "wifi", "pc2_signal",
	"coupling", "uncoupling", "oil_pump", "brake_sound_mute",
	"wheel_squeal", "bell", "coal_bunker", "watering",
	"crane_up", "crane_down", "crane_left", "crane_right", "crane_hook",
	"sifa", "firebox", "steam_release", "window", "buffer", "danger",
	"engineer_laugh", "stairs", "beacon_light", "side_lights",
	"turn_signal_left", "turn_signal_right",
}

var bigFredIconSet map[Icon]struct{}

func init() {
	bigFredIconSet = make(map[Icon]struct{}, len(bigFredIcons))
	for _, icon := range bigFredIcons {
		bigFredIconSet[icon] = struct{}{}
	}
}

// BigFredIcons returns the catalogue in display order.
func BigFredIcons() []Icon {
	out := make([]Icon, len(bigFredIcons))
	copy(out, bigFredIcons)
	return out
}

// IsBigFredIcon reports whether name is in the catalogue.
func IsBigFredIcon(name string) bool {
	_, ok := bigFredIconSet[Icon(name)]
	return ok
}

// iconFromZ21 maps a Z21 functions.image_name onto a BigFred slug.
// Names with no reasonable pictogram map to unspecified.
var iconFromZ21 = map[string]Icon{
	"empty":                       IconUnspecified,
	"neutral":                     IconUnspecified,
	"acc_delay":                   IconUnspecified,
	"brake_delay":                 IconUnspecified,
	"drain_mud":                   IconUnspecified,
	"preheat":                     IconUnspecified,
	"rail_crossing":               IconUnspecified,
	"light":                       "light",
	"light2":                      "light",
	"light_abstract":              "light",
	"interior_light":              "interior_light",
	"tish_lamp":                   "interior_light",
	"cabin_light":                 "cab_light",
	"cockpit_light_left":          "cab_light",
	"cockpit_light_right":         "cab_light",
	"main_beam":                   "headlight",
	"main_beam2":                  "headlight",
	"back_light":                  "red_lights",
	"all_round_light":             "beacon_light",
	"cycle_light":                 "beacon_light",
	"destination_plate_light":     "destination_board_lights",
	"licence_plate_light":         "destination_board_lights",
	"stair_light":                 "shunting_steps_light",
	"sidelights":                  "side_lights",
	"coach_side_light_off":        "side_lights",
	"coach_side_light_off_2":      "side_lights",
	"horn_high":                   "horn_high",
	"horn_low":                    "horn_low",
	"horn_two_sound":              "horn_high",
	"bugle":                       "horn_high",
	"whistle_long":                "whistle",
	"whistle_short":               "whistle",
	"conductor_signal":            "whistle",
	"bell":                        "bell",
	"sound1":                      "sound",
	"sound2":                      "sound",
	"sound3":                      "sound",
	"sound4":                      "sound",
	"clef":                        "sound",
	"louder":                      "volume_up",
	"quiter":                      "volume_down",
	"mute":                        "mute_sounds",
	"compressor":                  "compressor",
	"air_pump":                    "compressor",
	"sound_brake":                 "brake_sound",
	"door_open":                   "door",
	"door_close":                  "door",
	"couple":                      "coupling",
	"decouple":                    "uncoupling",
	"hump_gear":                   "shunting_mode",
	"hump_funk":                   "shunting_mode",
	"forward_take_power":          "pantograph",
	"forward_take_power_on":       "pantograph",
	"backward_take_power_on":      "pantograph",
	"curve_sound":                 "wheel_squeal",
	"sanden":                      "sander",
	"sifa":                        "sifa",
	"fan":                         "fan",
	"fan_strong":                  "fan",
	"blower":                      "fan",
	"injector":                    "injector",
	"feed_pump":                   "injector",
	"firebox":                     "firebox",
	"shaking_grates":              "firebox",
	"steam":                       "smoke",
	"dump_steam":                  "steam_release",
	"valve":                       "valve",
	"drain_valve":                 "valve",
	"drainage":                    "valve",
	"handbrake":                   "hand_brake",
	"weight":                      "heavy_load",
	"puffer_kick":                 "buffer",
	"rail_kick":                   "buffer",
	"scoop_coal":                  "coal_bunker",
	"scoop_coal_sound":            "coal_shoveling",
	"generator":                   "engine",
	"diesel_generator":            "engine",
	"dynamo":                      "engine",
	"diesel_regulation_step_up":   "engine",
	"diesel_regulation_step_down": "engine",
}

// iconFromPIKO maps a PIKO function_keys id, stored as a decimal string.
// The names come from the SmartControl icon captions shipped with the EP09 set.
var iconFromPIKO = map[string]Icon{
	"0":  IconUnspecified,
	"3":  "light",             // światła czołowe
	"4":  "cab_light",         // oświetlenie kabiny
	"6":  "sound",             // dźwięk silnika / głośnik
	"7":  "volume_up",         // regulacja głośności
	"8":  "horn_high",         // syrena / trąbka
	"9":  "shunting_mode",     // tryb manewrowy
	"13": "pantograph",        // pantograf
	"14": "headlight",         // światła długie
	"16": "speaker",           // zapowiedź stacyjna
	"17": "door",              // drzwi
	"23": "wheel_squeal",      // pisk kół
	"40": "engine_room_light", // oświetlenie przedziału maszynowego
	"42": "side_lights",       // światła manewrowe / podwójne
	"50": "light",             // światła czołowe 3-punktowe
	"51": "red_lights",        // światła końca składu
	"63": "compressor",        // sprężarka
	"65": "mute_sounds",       // tryb tunelowy
	"84": "radio_command",     // radio w kabinie
}

// ToBigFredIcon returns the BigFred catalogue slug for this function.
// An unknown source icon becomes unspecified.
func (f LocoFunction) ToBigFredIcon() Icon {
	if icon, ok := iconFromZ21[f.Icon]; ok {
		return icon
	}
	if icon, ok := iconFromPIKO[f.Icon]; ok {
		return icon
	}
	if IsBigFredIcon(f.Icon) {
		return Icon(f.Icon)
	}
	return IconUnspecified
}
