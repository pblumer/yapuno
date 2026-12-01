package calls

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/pblumer/yapuno/internal/familydashboard"
)

var (
	ErrForbidden = errors.New("not allowed to change calls for this child")
	ErrInvalid   = errors.New("invalid call setting")
)

// Families resolves the children a guardian currently answers for.
type Families interface {
	Cards(guardianID, tenantID string) []familydashboard.ChildCard
}

// Setting is what the guardians decided for one child.
type Setting struct {
	// Enabled says the child may be called by other children at all.
	Enabled bool
	Quiet   QuietTime
}

type key struct{ tenant, child string }

type window struct {
	Start int  `json:"start"`
	End   int  `json:"end"`
	Off   bool `json:"off,omitempty"`
}

type row struct {
	TenantID string  `json:"tenant_id"`
	ChildID  string  `json:"child_id"`
	CallsOff bool    `json:"calls_off,omitempty"`
	Quiet    *window `json:"quiet,omitempty"`
}

type settingsFile struct {
	Children []row `json:"children"`
}

// Settings stores the guardians' call decisions per child. Only decisions
// that differ from the default (calls allowed, DefaultQuiet) are stored. It
// is single-writer per file.
type Settings struct {
	mu       sync.Mutex
	path     string
	families Families
	loc      *time.Location
	rows     map[key]Setting
}

const maxFile = 4 << 20

// OpenSettings loads the file or prepares a new one. Quiet times are read in
// loc. It fails closed on insecure files, unknown fields, invalid windows,
// empty rows and duplicates.
func OpenSettings(path string, families Families, loc *time.Location) (*Settings, error) {
	if path == "" || families == nil || loc == nil {
		return nil, ErrInvalid
	}
	s := &Settings{path: path, families: families, loc: loc, rows: map[key]Setting{}}
	stat, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Mode().Perm()&0077 != 0 || stat.Size() > maxFile {
		return nil, fmt.Errorf("%w: call settings must be a private regular file", ErrInvalid)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f settingsFile
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("%w: decode call settings", ErrInvalid)
	}
	for _, r := range f.Children {
		k := key{r.TenantID, r.ChildID}
		if r.TenantID == "" || r.ChildID == "" {
			return nil, fmt.Errorf("%w: call settings record", ErrInvalid)
		}
		if _, dup := s.rows[k]; dup {
			return nil, fmt.Errorf("%w: duplicate call settings record", ErrInvalid)
		}
		set := Setting{Enabled: !r.CallsOff, Quiet: DefaultQuiet}
		if r.Quiet != nil {
			set.Quiet = QuietTime{Start: r.Quiet.Start, End: r.Quiet.End, Off: r.Quiet.Off}
			if !set.Quiet.Valid() {
				return nil, fmt.Errorf("%w: quiet time", ErrInvalid)
			}
		}
		if isDefault(set) {
			return nil, fmt.Errorf("%w: empty call settings record", ErrInvalid)
		}
		s.rows[k] = set
	}
	return s, nil
}

func isDefault(set Setting) bool { return set.Enabled && set.Quiet == DefaultQuiet }

// Location is the time zone quiet times are read in.
func (s *Settings) Location() *time.Location { return s.loc }

// Child returns the current setting of one child (the default if none).
func (s *Settings) Child(tenantID, childID string) Setting {
	s.mu.Lock()
	defer s.mu.Unlock()
	if set, ok := s.rows[key{tenantID, childID}]; ok {
		return set
	}
	return Setting{Enabled: true, Quiet: DefaultQuiet}
}

// Callable reports whether the child may be called by other children at
// now: calls allowed and not in its quiet time.
func (s *Settings) Callable(tenantID, childID string, now time.Time) bool {
	if tenantID == "" || childID == "" {
		return false
	}
	set := s.Child(tenantID, childID)
	return set.Enabled && !set.Quiet.Active(now, s.loc)
}

// SetEnabled switches calls from other children on or off for one child.
// The guardian must currently be allowed to approve contacts for it.
func (s *Settings) SetEnabled(guardianID, tenantID, childID string, on bool) error {
	return s.change(guardianID, tenantID, childID, func(set *Setting) { set.Enabled = on })
}

// SetQuiet replaces the child's quiet time.
func (s *Settings) SetQuiet(guardianID, tenantID, childID string, q QuietTime) error {
	if !q.Valid() {
		if !s.mayChange(guardianID, tenantID, childID) {
			return ErrForbidden
		}
		return ErrInvalid
	}
	return s.change(guardianID, tenantID, childID, func(set *Setting) { set.Quiet = q })
}

func (s *Settings) change(guardianID, tenantID, childID string, apply func(*Setting)) error {
	if !s.mayChange(guardianID, tenantID, childID) {
		return ErrForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := key{tenantID, childID}
	set, ok := s.rows[k]
	if !ok {
		set = Setting{Enabled: true, Quiet: DefaultQuiet}
	}
	apply(&set)
	if old, had := s.rows[k]; had && old == set || !had && isDefault(set) {
		return nil
	}
	next := make(map[key]Setting, len(s.rows)+1)
	for k2, v := range s.rows {
		next[k2] = v
	}
	if isDefault(set) {
		delete(next, k)
	} else {
		next[k] = set
	}
	return s.commit(next)
}

func (s *Settings) mayChange(guardianID, tenantID, childID string) bool {
	if guardianID == "" || tenantID == "" || childID == "" {
		return false
	}
	for _, c := range s.families.Cards(guardianID, tenantID) {
		if c.ID == childID && c.Permissions.ApproveContacts {
			return true
		}
	}
	return false
}

// PurgeChild removes the setting of one child. It is a trusted call for the
// deletion of a child profile.
func (s *Settings) PurgeChild(tenantID, childID string) error {
	if tenantID == "" || childID == "" {
		return ErrInvalid
	}
	return s.purge(func(k key) bool { return k.tenant == tenantID && k.child == childID })
}

// PurgeTenant removes the settings of every child of one family.
func (s *Settings) PurgeTenant(tenantID string) error {
	if tenantID == "" {
		return ErrInvalid
	}
	return s.purge(func(k key) bool { return k.tenant == tenantID })
}

func (s *Settings) purge(match func(key) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := map[key]Setting{}
	for k, v := range s.rows {
		if !match(k) {
			next[k] = v
		}
	}
	if len(next) == len(s.rows) {
		return nil
	}
	return s.commit(next)
}

// commit replaces the file atomically and only then the in-memory state.
func (s *Settings) commit(next map[key]Setting) error {
	f := settingsFile{Children: make([]row, 0, len(next))}
	for k, v := range next {
		r := row{TenantID: k.tenant, ChildID: k.child, CallsOff: !v.Enabled}
		if v.Quiet != DefaultQuiet {
			r.Quiet = &window{Start: v.Quiet.Start, End: v.Quiet.End, Off: v.Quiet.Off}
		}
		f.Children = append(f.Children, r)
	}
	sort.Slice(f.Children, func(i, j int) bool {
		a, b := f.Children[i], f.Children[j]
		return a.TenantID+"\x00"+a.ChildID < b.TenantID+"\x00"+b.ChildID
	})
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".yapuno-calls-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	s.rows = next
	return nil
}
