package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"ucu/internal/fileutil"
)

type codexState struct {
	Path       string                 `json:"path"`
	NewFile    bool                   `json:"new_file,omitempty"`
	Connection string                 `json:"connection,omitempty"`
	Plugins    map[string]codexChange `json:"plugins,omitempty"`
	// Nil has not been considered yet; an empty string records the user's choice.
	Approval *string `json:"approval,omitempty"`
}

func readCodexState(path string) (codexState, error) {
	var state codexState
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(data, &state)
	return state, err
}

func (s codexState) save(path string) error {
	if s.Connection == "" && len(s.Plugins) == 0 && s.Approval == nil {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return fileutil.WriteWhole(path, data)
}

func codexStateForConfig(statePath, configPath string) (codexState, error) {
	state, err := readCodexState(statePath)
	if err != nil || state.Connection == "" || state.Path == configPath || configPath == "" {
		return state, err
	}
	if _, err := os.Stat(state.Path); !os.IsNotExist(err) {
		return state, err
	}
	data, err := readCodexSettings(configPath)
	if err != nil || data == nil {
		return state, err
	}
	doc, err := readCodexDocument(data)
	if err != nil {
		return state, err
	}
	owned, err := ownsCodexServer(doc, state.Connection)
	if err != nil || !owned {
		return state, err
	}
	state.Path = configPath
	return state, state.save(statePath)
}

func connectCodex(statePath, configPath, command string) error {
	state, err := codexStateForConfig(statePath, configPath)
	if err != nil {
		return err
	}
	if state.Path != "" && state.Path != configPath {
		if len(state.Plugins) == 0 && codexEntryGone(state.Path) {
			state = codexState{}
			if err := state.save(statePath); err != nil {
				return err
			}
		} else {
			return fmt.Errorf("restore the previous Codex settings before connecting a different installation")
		}
	}
	data, err := readCodexSettings(configPath)
	if err != nil {
		return err
	}
	doc, err := readCodexDocument(data)
	if err != nil {
		return err
	}
	if doc.table(serverKey) != nil {
		// An existing server entry belongs to the user, including its disabled state.
		return nil
	}
	previous := state
	state.Path = configPath
	state.NewFile = data == nil || state.NewFile
	state.Connection = newlines(data, codexEntry(command))
	state.Approval = nil
	next := replaceBytes(data, len(data), len(data), state.Connection)
	if _, err := readCodexDocument(next); err != nil {
		return err
	}
	return state.apply(statePath, previous, data, next)
}

func reconcileCodex(statePath, configPath string, enabled, desktop bool) error {
	state, err := codexStateForConfig(statePath, configPath)
	if err != nil {
		return err
	}
	if state.Path != "" && state.Path != configPath {
		if err := restoreCodex(statePath, state, true); err != nil {
			return err
		}
		state = codexState{}
	}
	if !enabled {
		return restoreCodex(statePath, state, false)
	}
	data, err := readCodexSettings(configPath)
	if err != nil || data == nil {
		return err
	}
	doc, err := readCodexDocument(data)
	if err != nil {
		return err
	}
	if !doc.connected() {
		return restoreCodex(statePath, state, false)
	}
	if !desktop && len(state.Plugins) != 0 {
		restored, err := restoreCodexPlugins(data, state.Plugins)
		if err != nil {
			return err
		}
		if err := writeCodexSettings(configPath, data, restored); err != nil {
			return err
		}
		state.Plugins = nil
		if err := state.save(statePath); err != nil {
			return err
		}
		data = restored
		doc, err = readCodexDocument(data)
		if err != nil {
			return err
		}
	}
	previous := state
	state.Plugins = maps.Clone(state.Plugins)
	next, updated, err := state.addApproval(data, doc, configPath)
	if err != nil {
		return err
	}
	var plugins []string
	if desktop {
		plugins = managedCodexPlugins
	}
	for _, name := range plugins {
		doc, err := readCodexDocument(next)
		if err != nil {
			return err
		}
		var change codexChange
		next, change, err = disableCodexPlugin(next, doc, name)
		if err != nil {
			return err
		}
		if change == (codexChange{}) {
			continue
		}
		prevPlugin, tracked := state.Plugins[name]
		if !tracked || prevPlugin.Inserted != "" && change.Inserted != "" {
			if state.Plugins == nil {
				state.Plugins = make(map[string]codexChange)
			}
			state.Plugins[name], state.Path = change, configPath
			updated = true
		}
	}
	if !updated {
		return writeCodexSettings(configPath, data, next)
	}
	return state.apply(statePath, previous, data, next)
}

func (state codexState) apply(statePath string, previous codexState, data, next []byte) error {
	if err := state.save(statePath); err != nil {
		return err
	}
	if err := writeCodexSettings(state.Path, data, next); err != nil {
		return errors.Join(err, previous.save(statePath))
	}
	return nil
}

func restoreCodex(statePath string, state codexState, uninstall bool) error {
	ownsApproval := state.Approval != nil && *state.Approval != ""
	hasConnection := state.Connection != "" || state.Approval != nil
	if len(state.Plugins) == 0 && !ownsApproval && (!uninstall || !hasConnection) {
		return nil
	}
	data, err := readCodexSettings(state.Path)
	if err != nil {
		return err
	}
	next := data
	if data != nil {
		serverOwned := true
		if state.Connection != "" {
			doc, err := readCodexDocument(data)
			if err != nil {
				return err
			}
			if doc.table(serverKey) != nil {
				serverOwned, err = ownsCodexServer(doc, state.Connection)
				if err != nil {
					return err
				}
			}
		}
		if serverOwned {
			next, err = state.restoreApproval(next)
			if err != nil {
				return err
			}
		} else if !uninstall && len(state.Plugins) == 0 {
			return nil
		}
		next, err = restoreCodexPlugins(next, state.Plugins)
		if err != nil {
			return err
		}
		if uninstall && state.Connection != "" && serverOwned {
			doc, err := readCodexDocument(next)
			if err != nil {
				return err
			}
			next, err = removeCodexServer(next, doc, state.Connection)
			if err != nil {
				return err
			}
		}
	}
	if uninstall {
		state.Connection = ""
		state.Approval = nil
		if state.NewFile && len(next) == 0 {
			next = nil
		}
	}
	if err := writeCodexSettings(state.Path, data, next); err != nil {
		return err
	}
	state.Plugins = nil
	return state.save(statePath)
}

func restoreCodexPlugins(next []byte, plugins map[string]codexChange) ([]byte, error) {
	for _, name := range slices.Backward(managedCodexPlugins) {
		change, tracked := plugins[name]
		if !tracked {
			continue
		}
		doc, err := readCodexDocument(next)
		if err != nil {
			return nil, err
		}
		next, err = restoreCodexPlugin(next, doc, name, change)
		if err != nil {
			return nil, err
		}
	}
	return next, nil
}
