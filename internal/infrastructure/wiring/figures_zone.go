package wiring

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func LoadFiguresZone(localtime string) (*time.Location, error) {
	tz, specified := os.LookupEnv("TZ")
	if !specified {
		if loc, err := loadFiguresZoneFile(localtime); err == nil {
			return loc, nil
		}
		return time.Local, nil
	}
	loc, err := parseFiguresTZ(strings.TrimPrefix(tz, ":"))
	if err != nil {
		return nil, fmt.Errorf("invalid TZ %q: %w", tz, err)
	}
	return loc, nil
}

func parseFiguresTZ(tz string) (*time.Location, error) {
	switch {
	case tz == "":
		return time.FixedZone("+00:00", 0), nil
	case tz == "Local":
		return nil, fmt.Errorf("use a time zone name or an offset")
	case filepath.IsAbs(tz):
		return loadFiguresZoneFile(tz)
	case len(tz) == 6 && (tz[0] == '+' || tz[0] == '-'):
		hm, err := time.Parse("15:04", tz[1:])
		if err != nil {
			return nil, err
		}
		offset := hm.Hour()*3600 + hm.Minute()*60
		if tz[0] == '-' {
			offset = -offset
		}
		return time.FixedZone(tz, offset), nil
	default:
		return time.LoadLocation(tz)
	}
}

func loadFiguresZoneFile(path string) (*time.Location, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q is not a regular time zone file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	link, _ := os.Readlink(path)
	if link != "" && !filepath.IsAbs(link) {
		link = filepath.Join(filepath.Dir(path), link)
	}
	_, name, _ := strings.Cut(filepath.ToSlash(link), "/zoneinfo/")
	if link != "" && name == "" {
		resolved, _ := filepath.EvalSymlinks(path)
		_, name, _ = strings.Cut(filepath.ToSlash(resolved), "/zoneinfo/")
	}
	return time.LoadLocationFromTZData(name, data)
}
