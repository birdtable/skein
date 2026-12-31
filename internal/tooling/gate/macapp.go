package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"path"
	"slices"

	"github.com/birdtable/skein/internal/kernel/programs"
)

// appID is Skein.app's identifier: a Mac keeps what a person allowed an app
// by it, so it stays the same from release to release.
const appID = "dev.skein"

// app is the folder a Mac's archive holds the programs in. Its first part is
// named as the links are, so a line that moves skein and skein-* to a folder
// on PATH takes the app along.
var app = path.Join("skein-app", programs.Skein.Shown()+".app", "Contents") //nolint:gochecknoglobals // made of a constant

// macFaults is what the Mac archive at path a lacks: each program in
// Skein.app under the name a person is shown, a link to it by its plain name
// at the archive's top, which is what is typed and what a login item from
// before the app runs, and the app's own name, icon and identifier.
func macFaults(a string) []string {
	info, icon := path.Join(app, "Info.plist"), path.Join(app, "Resources", programs.Skein.Shown()+".icns")
	held, err := tarGz(a, info, icon)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", a, err)}
	}
	var faults []string
	for _, p := range programs.All() {
		file := path.Join(app, "MacOS", p.Shown())
		switch {
		case !slices.Contains(held.names, file):
			faults = append(faults, a+" does not carry "+file)
		case !held.runs[file]:
			faults = append(faults, a+"'s "+file+" is not a program a person may run")
		}
		if to := held.links[string(p)]; to != file {
			faults = append(faults, fmt.Sprintf("%s does not carry %s at its top as a link to %s: it leads to %q", a, p, file, to))
		}
	}
	if !bytes.HasPrefix(held.kept[icon], []byte("icns")) {
		faults = append(faults, a+" does not carry an icon at "+icon)
	}
	says, err := plistStrings(held.kept[info])
	if err != nil {
		return append(faults, fmt.Sprintf("%s's %s can't be read: %v", a, info, err))
	}
	name := programs.Skein.Shown()
	for _, want := range [][2]string{
		{"CFBundleIdentifier", appID}, {"CFBundleName", name}, {"CFBundleDisplayName", name},
		{"CFBundleExecutable", name}, {"CFBundleIconFile", name}, {"CFBundlePackageType", "APPL"},
	} {
		if got := says[want[0]]; got != want[1] {
			faults = append(faults, fmt.Sprintf("%s's %s says %s is %q, want %q", a, info, want[0], got, want[1]))
		}
	}
	return faults
}

// plistStrings is each key of the property list in b whose value is a string.
func plistStrings(b []byte) (map[string]string, error) {
	var list struct {
		Dict struct {
			Entries []struct {
				XMLName xml.Name
				Text    string `xml:",chardata"`
			} `xml:",any"`
		} `xml:"dict"`
	}
	if err := xml.Unmarshal(b, &list); err != nil {
		return nil, err
	}
	out, key := map[string]string{}, ""
	for _, e := range list.Dict.Entries {
		switch e.XMLName.Local {
		case "key":
			key = e.Text
		case "string":
			out[key] = e.Text
		}
	}
	return out, nil
}
