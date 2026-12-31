package planning

import (
	"fmt"
	"strings"
)

// Health is how a project is going. Only an update sets it; a project without
// one has no health.
type Health string

const (
	OnTrack  Health = "on_track"
	AtRisk   Health = "at_risk"
	OffTrack Health = "off_track"
)

func ParseHealth(value string) (Health, error) {
	health := Health(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(value)), "-", "_"))
	switch health {
	case OnTrack, AtRisk, OffTrack:
		return health, nil
	default:
		return "", fmt.Errorf("health must be on-track, at-risk or off-track")
	}
}

func (h Health) Word() string {
	switch h {
	case OnTrack:
		return "On track"
	case AtRisk:
		return "At risk"
	case OffTrack:
		return "Off track"
	}
	return ""
}
