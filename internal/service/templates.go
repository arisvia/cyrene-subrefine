package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/arisvia/cyrene-subrefine/internal/core/emitter"
)

// Templates is the loaded registry of full-config templates. There is
// exactly ONE generic template per client family; the per-delivery options
// (which inbounds, IPv6) are chosen at request time and baked into the link,
// so a single template serves every combination. File naming is the contract:
//
//	<dir>/singbox.json   official sing-box skeleton
//	<dir>/clash.yaml     mihomo skeleton (.yml accepted)
//
// Templates may use either marker spelling, "@cyrene-subrefine" (canonical)
// or the legacy "@subrefine"; marker parsing is delegated to the emitter
// loaders, which accept both.
type Templates struct {
	Singbox     *emitter.SingboxTemplate
	Clash       *emitter.ClashFullTemplate
	SingboxFile string
	ClashFile   string
}

// TemplateInspection describes template state for the admin console without
// exposing raw filesystem paths.
type TemplateInspection struct {
	DirConfigured bool                  `json:"dir_configured"`
	Singbox       emitter.FamilyOptions `json:"singbox"`
	Clash         emitter.FamilyOptions `json:"clash"`
	SingboxFile   string                `json:"singbox_file,omitempty"`
	ClashFile     string                `json:"clash_file,omitempty"`
}

// TemplateStore holds full-config templates with thread-safe hot reload. If a
// reload fails validation, the previously active templates remain in service.
type TemplateStore struct {
	dir     string
	mu      sync.RWMutex
	current *Templates
}

// NewTemplateStore loads initial templates from dir (if non-empty) and returns
// a reloadable registry.
func NewTemplateStore(dir string) (*TemplateStore, error) {
	ts := &TemplateStore{dir: dir}
	if dir != "" {
		t, err := LoadTemplates(dir)
		if err != nil {
			return nil, err
		}
		ts.current = t
	}
	return ts, nil
}

// Reload re-reads and validates templates from disk, swapping atomically only
// when every present template parses cleanly.
func (ts *TemplateStore) Reload() error {
	if ts.dir == "" {
		return errors.New("template directory is not configured (CYRENE_TEMPLATES unset)")
	}
	next, err := LoadTemplates(ts.dir)
	if err != nil {
		return err
	}
	ts.mu.Lock()
	ts.current = next
	ts.mu.Unlock()
	return nil
}

// Inspect returns read-only status metadata for the admin console.
func (ts *TemplateStore) Inspect() TemplateInspection {
	ts.mu.RLock()
	cur := ts.current
	dirConfigured := ts.dir != ""
	ts.mu.RUnlock()

	sb, cl := cur.Options()
	insp := TemplateInspection{
		DirConfigured: dirConfigured,
		Singbox:       sb,
		Clash:         cl,
	}
	if cur != nil {
		insp.SingboxFile = cur.SingboxFile
		insp.ClashFile = cur.ClashFile
	}
	return insp
}

func (ts *TemplateStore) Options() (singbox, clash emitter.FamilyOptions) {
	ts.mu.RLock()
	cur := ts.current
	ts.mu.RUnlock()
	return cur.Options()
}

func (ts *TemplateStore) SingboxTemplate() *emitter.SingboxTemplate {
	ts.mu.RLock()
	cur := ts.current
	ts.mu.RUnlock()
	return cur.SingboxTemplate()
}

func (ts *TemplateStore) ClashTemplate() *emitter.ClashFullTemplate {
	ts.mu.RLock()
	cur := ts.current
	ts.mu.RUnlock()
	return cur.ClashTemplate()
}

// LoadTemplates reads the fixed template files from dir. An empty dir means
// the feature is off (nil, nil); a missing individual file just means that
// family has no full-config template.
func LoadTemplates(dir string) (*Templates, error) {
	if dir == "" {
		return nil, nil
	}
	t := &Templates{}

	if data, ok, err := readTemplateFile(dir, "singbox.json"); err != nil {
		return nil, err
	} else if ok {
		tmpl, err := emitter.LoadSingboxTemplate(data)
		if err != nil {
			return nil, fmt.Errorf("singbox.json: %w", err)
		}
		t.Singbox = tmpl
		t.SingboxFile = "singbox.json"
	}

	for _, name := range []string{"clash.yaml", "clash.yml"} {
		data, ok, err := readTemplateFile(dir, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		tmpl, err := emitter.LoadClashFullTemplate(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		t.Clash = tmpl
		t.ClashFile = name
		break
	}

	return t, nil
}

func readTemplateFile(dir, name string) ([]byte, bool, error) {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("read %s: %w", name, err)
	}
	return data, true, nil
}

// Empty reports whether no full-config template was loaded at all.
func (t *Templates) Empty() bool { return t == nil || (t.Singbox == nil && t.Clash == nil) }

// Options reports the declared inbound kinds per family so the console renders
// only switches that mean something for the loaded templates.
func (t *Templates) Options() (singbox, clash emitter.FamilyOptions) {
	singbox, clash = emitter.FamilyOptions{Inbounds: []string{}}, emitter.FamilyOptions{Inbounds: []string{}}
	if t == nil {
		return
	}
	if t.Singbox != nil {
		singbox.Available = true
		if ins := t.Singbox.InboundOptions(); ins != nil {
			singbox.Inbounds = ins
		}
	}
	if t.Clash != nil {
		clash.Available = true
		if ins := t.Clash.InboundOptions(); ins != nil {
			clash.Inbounds = ins
		}
	}
	return
}

// SingboxTemplate returns the sing-box full-config template, nil when absent.
func (t *Templates) SingboxTemplate() *emitter.SingboxTemplate {
	if t == nil {
		return nil
	}
	return t.Singbox
}

// ClashTemplate returns the clash full-config template, nil when absent.
func (t *Templates) ClashTemplate() *emitter.ClashFullTemplate {
	if t == nil {
		return nil
	}
	return t.Clash
}
