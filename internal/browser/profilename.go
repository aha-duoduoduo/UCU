package browser

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
)

// profileOf is the folder of the browser profile, in dataDir, whose UCU extension keeps
// instance, and the name the user gave it ("工作", "个人"), "" when it is not found. No browser tells an extension its
// profile, so the profile is the one whose folder holds the instance: the extension keeps it in
// IndexedDB, which Chrome 154 stores as SQLite, the string as it is (2026-12-18). The names are
// in the data folder's Local State.
func profileOf(dataDir, instance string) (folder, name string) {
	if dataDir == "" || instance == "" {
		return "", ""
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "Local State"))
	if err != nil {
		return "", ""
	}
	var state struct {
		Profile struct {
			InfoCache map[string]struct {
				Name string `json:"name"`
			} `json:"info_cache"`
		} `json:"profile"`
	}
	if json.Unmarshal(raw, &state) != nil {
		return "", ""
	}
	for dir, info := range state.Profile.InfoCache {
		if folder := filepath.Join(dataDir, dir); keeps(folder, instance) {
			return folder, info.Name
		}
	}
	return "", ""
}

// extensionData are the stores of the UCU extension's IndexedDB in a profile's folder. They go
// away with the extension.
func extensionData(profile string) []string {
	stores, _ := filepath.Glob(filepath.Join(profile, "IndexedDB", "chrome-extension_"+ExtensionID+"_*"))
	return stores
}

// keeps is whether the UCU extension's IndexedDB in a profile's folder holds text.
func keeps(profile, text string) bool {
	for _, store := range extensionData(profile) {
		found := false
		_ = filepath.WalkDir(store, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || found {
				return nil
			}
			if b, err := os.ReadFile(path); err == nil && bytes.Contains(b, []byte(text)) {
				found = true
			}
			return nil
		})
		if found {
			return true
		}
	}
	return false
}
