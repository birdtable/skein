package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/programs"
)

// appID is the app's identifier: a system keeps what a person allowed an app
// by it, so it stays the same from release to release.
const appID = "dev.skein"

// A layout is what a system's folder under packaging adds to its archive,
// and so where the programs lie in it: the files, by their place in the
// archive, and the links at its top, by the file each leads to.
type layout struct {
	files map[string][]byte
	links map[string]string
}

// layoutFor is the folder under packaging of the system archive a is for, as
// its name says, "" where it has none: its programs lie at the top then.
func layoutFor(packaging, a string) string {
	dirs, _ := os.ReadDir(packaging) //nolint:errcheck // with no folder read, an archive is held to the plain names
	for _, d := range dirs {
		if strings.Contains(filepath.Base(a), "_"+d.Name()+"_") {
			return filepath.Join(packaging, d.Name())
		}
	}
	return ""
}

// readLayout reads the layout in dir: its folder links holds the links, each
// other folder goes into the archive as it is, and a file beside them, such as
// the icon's drawing, does not.
func readLayout(dir string) (layout, error) {
	l := layout{files: map[string][]byte{}, links: map[string]string{}}
	return l, filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Dir(file) == dir {
			return err
		}
		if filepath.Dir(file) == filepath.Join(dir, "links") {
			to, err := os.Readlink(file)
			l.links[d.Name()] = filepath.ToSlash(to)
			return err
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		l.files[filepath.ToSlash(rel)], err = os.ReadFile(file) //nolint:gosec // this repo's own packaging
		return err
	})
}

// layoutFaults is what the archive at path a lacks of the layout in dir: each
// file as it is there, and each program under the name a person is shown,
// with a link to it by its plain name at the top, which is what is typed and
// what a login item from before the app runs. The layout itself is held to
// saying the app's name, icon and identifier.
func layoutFaults(a, dir string) []string {
	l, err := readLayout(dir)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", dir, err)}
	}
	held, err := tarGz(a, slices.Collect(maps.Keys(l.files))...)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", a, err)}
	}
	var faults []string
	for _, p := range programs.All() {
		file := l.links[string(p)]
		if path.Base(file) != p.Shown() {
			faults = append(faults, fmt.Sprintf("%s has no link %s to %s: it leads to %q", dir, p, p.Shown(), file))
			continue
		}
		if !slices.Contains(held.names, file) {
			faults = append(faults, a+" does not carry "+file)
		}
		if to := held.links[string(p)]; to != file {
			faults = append(faults, fmt.Sprintf("%s does not carry %s at its top as a link to %s: it leads to %q", a, p, file, to))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(l.files)) {
		if got, ok := held.kept[name]; !ok || !bytes.Equal(got, l.files[name]) {
			faults = append(faults, fmt.Sprintf("%s does not carry %s as %s has it", a, name, dir))
		}
	}
	if len(faults) > 0 {
		return faults
	}
	if err := saysItsApp(held.kept); err != nil {
		faults = append(faults, fmt.Sprintf("%s: %v", a, err))
	}
	return faults
}

// saysItsApp is why files don't make one app of skein's name, icon and
// identifier, nil where they do.
func saysItsApp(files map[string][]byte) error {
	const id = "CFBundleIdentifier"
	for _, b := range files {
		if !bytes.Contains(b, []byte("<key>"+id+"</key>")) {
			continue
		}
		says, err := listStrings(b)
		if err != nil {
			return fmt.Errorf("the app's list can't be read: %w", err)
		}
		name := programs.Skein.Shown()
		for key, want := range map[string]string{
			id: appID, "CFBundleName": name, "CFBundleDisplayName": name, "CFBundleExecutable": name, "CFBundlePackageType": "APPL",
		} {
			if says[key] != want {
				err = errors.Join(err, fmt.Errorf("%s is %q, want %q", key, says[key], want))
			}
		}
		for file, b := range files {
			if strings.TrimSuffix(path.Base(file), path.Ext(file)) == says["CFBundleIconFile"] && bytes.HasPrefix(b, []byte("icns")) {
				return err
			}
		}
		return errors.Join(err, fmt.Errorf("no icon is called %q", says["CFBundleIconFile"]))
	}
	return errors.New("nothing in it says the app's identifier")
}

// listStrings is each key of the property list in b whose value is a string.
func listStrings(b []byte) (map[string]string, error) {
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
