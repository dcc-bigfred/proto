// Package domain is the locomotive dump shared by controller export parsers.
package domain

import "time"

// Button is how a function key behaves.
type Button int

const (
	// ButtonLatch stays on until pressed again.
	ButtonLatch Button = 0
	// ButtonMomentary is on only while pressed.
	ButtonMomentary Button = 1
	// ButtonTimed turns on for Duration seconds.
	ButtonTimed Button = 2
)

// Momentary reports whether the key is held only while pressed or for Duration.
func (b Button) Momentary() bool {
	return b == ButtonMomentary || b == ButtonTimed
}

// Loco is one locomotive.
type Loco struct {
	// Name is the short name shown in the locomotive list.
	Name string
	// FullName is the longer description, when the source has one.
	FullName string
	// Address is the DCC address.
	Address int
	// MaxSpeed is the speed cap stored by the source, in that source's unit.
	// Zero means the file did not record one.
	MaxSpeed int
	// Active is true when the source marks the locomotive as in use.
	// A PIKO set has no such flag, so that parser reports the locomotive as active.
	Active bool
	// ArticleNumber, DecoderType, Owner and Description are optional catalogue fields.
	ArticleNumber string
	DecoderType   string
	Owner         string
	Description   string
	// ImageName is the photo filename. It is a bare name, not a directory path.
	ImageName string
	// Image is the photo bytes. Nil when the locomotive has no picture.
	Image []byte
	// Functions are the locomotive's DCC function keys, in source order.
	Functions []LocoFunction

	// ID is the BigFred vehicle id, such as "V-…". Empty when the source has none.
	ID string
	// ExternalID is the id assigned by an external catalogue. Nil when unset.
	ExternalID *string
	// Source names the system that assigned ExternalID. Empty means unset.
	Source string
	// Kind is the BigFred vehicle class, such as "loco" or "wagon".
	Kind string
	// Number is the road number or inventory tag, separate from Name.
	Number string
	// Carrier, Assignment, RevisionDate and Epoch are optional catalogue metadata.
	Carrier      string
	Assignment   string
	RevisionDate *time.Time
	Epoch        string
	// Rp1Function and EmergencyLightsFunction are F0–F31 indexes for the dead-man's switch.
	Rp1Function             uint8
	EmergencyLightsFunction uint8
	// DeadManSwitchOption is "stop", "stop_horn", or "stop_horn_emergency_lights".
	DeadManSwitchOption string
	// TemplateID links the vehicle to a function template. Nil when unset.
	TemplateID *uint
	// FunctionsDetachedAt is set after the vehicle's functions are copied off the template.
	FunctionsDetachedAt *time.Time
}

// LocoFunction is one DCC function key.
//
// Name is the short label. Empty means the source only selected an icon and the
// controller shows that icon's built-in caption.
// Icon is a catalog key: a Z21 name such as "horn_high", or a PIKO decimal id such as "8".
// Unconfigured keys stay in the list with Configured false.
type LocoFunction struct {
	// Key is the DCC function number. 0 is F0.
	Key int
	// Name is the short label.
	Name string
	// Button is latch, momentary, or timed.
	Button Button
	// Momentary is true for a push-button or a timed button.
	Momentary bool
	// Duration is the timed-button on-time. Empty or "0.0" means no timer is set.
	Duration string
	// Icon is the source controller's icon key: a Z21 name such as "horn_high",
	// or a PIKO decimal id such as "8". ToBigFredIcon maps it onto the BigFred catalogue.
	Icon string
	// Position is the slot in the source's function list.
	Position int
	// Configured is false for an empty slot the source still stores.
	Configured bool
	// ShowNumber is true when the source shows the function number on the key.
	ShowNumber bool
	// ID is the BigFred dcc_functions row id. Zero when the source has none.
	ID uint
	// VehicleID is the owning vehicle id. Nil when the row belongs to a template.
	VehicleID *string
	// TemplateID is the owning template id. Nil when the row belongs to a vehicle.
	TemplateID *uint
}
