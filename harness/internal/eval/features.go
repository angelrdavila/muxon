package eval

import (
	"fmt"
	"sort"
	"strings"
)

// FeatureControls selects harness mechanisms for one experiment arm. The zero
// value is not meaningful; use DefaultFeatureControls and override explicit
// entries.
type FeatureControls struct {
	Salvage              bool
	Compaction           bool
	LoopDetection        bool
	VerificationFeedback bool
	Escalation           bool
	explicit             map[string]bool
}

// DefaultFeatureControls enables every production mechanism.
func DefaultFeatureControls() FeatureControls {
	return FeatureControls{
		Salvage:              true,
		Compaction:           true,
		LoopDetection:        true,
		VerificationFeedback: true,
		Escalation:           true,
	}
}

var featureNames = []string{
	"salvage", "compaction", "loop_detection", "verification_feedback", "escalation",
}

// ParseFeatureControls validates typed feature toggles. Unknown names fail so a
// matrix cannot claim a mechanism it does not apply.
func ParseFeatureControls(values map[string]bool) (FeatureControls, error) {
	controls := DefaultFeatureControls()
	controls.explicit = make(map[string]bool, len(values))
	for name, enabled := range values {
		key := strings.ToLower(strings.TrimSpace(name))
		switch key {
		case "salvage":
			controls.Salvage = enabled
		case "compaction":
			controls.Compaction = enabled
		case "loop_detection":
			controls.LoopDetection = enabled
		case "verification_feedback":
			controls.VerificationFeedback = enabled
		case "escalation":
			controls.Escalation = enabled
		default:
			return FeatureControls{}, fmt.Errorf("unsupported feature %q (supported: %s)", name, strings.Join(featureNames, ", "))
		}
		controls.explicit[key] = true
	}
	return controls, nil
}

// Explicit reports whether a toggle was named in the matrix.
func (f FeatureControls) Explicit(name string) bool {
	return f.explicit[strings.ToLower(strings.TrimSpace(name))]
}

// KnownFeatureNames returns the supported toggle names in stable order.
func KnownFeatureNames() []string {
	out := append([]string(nil), featureNames...)
	sort.Strings(out)
	return out
}

var supportedOverrides = map[string][]string{
	"tool_protocol":     {"native", "two_step", "fenced"},
	"prompt_variant":    {"compact", "standard"},
	"edit_format":       {"search_replace", "udiff"},
	"structured_output": {"none", "json_object", "json_schema"},
}

// OverrideHelp lists the overrides and their values.
func OverrideHelp() string {
	names := make([]string, 0, len(supportedOverrides))
	for name, values := range supportedOverrides {
		names = append(names, name+"="+strings.Join(values, "|"))
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// ValidateArmFeatures rejects overrides and toggle combinations the harness
// cannot actually apply to this arm.
func ValidateArmFeatures(model ModelSpec, protocol string) error {
	for key, value := range model.Overrides {
		allowed, ok := supportedOverrides[key]
		if !ok {
			return fmt.Errorf("unsupported capability override %q", key)
		}
		if !containsString(allowed, value) {
			return fmt.Errorf("unsupported %s value %q (supported: %s)", key, value, strings.Join(allowed, ", "))
		}
	}
	controls, err := ParseFeatureControls(model.Features)
	if err != nil {
		return err
	}
	if protocol == "native" {
		if value, ok := model.Overrides["structured_output"]; ok && value != "none" {
			return fmt.Errorf("structured_output %q is unsupported with native tool protocol", value)
		}
		if controls.Explicit("salvage") {
			return fmt.Errorf("salvage is unsupported with native tool protocol")
		}
	}
	return nil
}
