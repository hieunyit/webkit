package corecatalog

import (
	"bytes"
	_ "embed" // profiles.yaml
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed profiles.yaml
var rawProfiles []byte

// MaxBundleRisk is the highest catalog risk a bundle may grant (plan v2 §3.3): L3 (personal data such as e-mail) and
// L4 are declared and approved one by one, never through a profile.
const MaxBundleRisk = "L2"

// ProfileSet is the parsed profiles.yaml: the versioned capability bundles of plan v2 §2.1-2.2.
type ProfileSet struct {
	ProfilesVersion int               `yaml:"profiles_version"`
	Profiles        []Profile         `yaml:"profiles"`
	Unsupported     map[string]string `yaml:"unsupported"` // bundle-like names refused by `use`, with what to write instead
}

// Profile is one version of a profile (standard@1). A released version never changes.
type Profile struct {
	ID      string   `yaml:"id"`
	Version int      `yaml:"version"`
	Summary string   `yaml:"summary"`
	MaxRisk string   `yaml:"max_risk"`
	Bundles []Bundle `yaml:"bundles"`
}

// Bundle is a named set of explicit capabilities (capabilities.use: [<id>]).
type Bundle struct {
	ID       string   `yaml:"id"`
	Summary  string   `yaml:"summary"`
	CoreRead []string `yaml:"core_read"` // core_api views (capabilities.core_read)
	Notify   bool     `yaml:"notify"`    // capabilities.notify (core_api.notify_send)
	// DatasetsRead are core datasets of the catalog (capabilities.datasets_read, plan v2 A8). A bundle grants the
	// plugin the right to ask for them; the current actor's permissions and the provider's scope still apply.
	DatasetsRead []string `yaml:"datasets_read"`
}

// Ref is "<id>@<version>", the value of plugin.yaml `profile:`.
func (p Profile) Ref() string { return p.ID + "@" + strconv.Itoa(p.Version) }

// Bundle returns the bundle id of p.
func (p Profile) Bundle(id string) (Bundle, bool) {
	for _, b := range p.Bundles {
		if b.ID == id {
			return b, true
		}
	}
	return Bundle{}, false
}

// BundleIDs are the bundle ids of p, sorted.
func (p Profile) BundleIDs() []string {
	out := make([]string, 0, len(p.Bundles))
	for _, b := range p.Bundles {
		out = append(out, b.ID)
	}
	slices.Sort(out)
	return out
}

// Risk is the highest catalog risk of what b grants.
func (b Bundle) Risk(c *Catalog) string {
	risk := "L0"
	for _, v := range b.CoreRead {
		if o, ok := c.Lookup(v); ok && o.Risk > risk {
			risk = o.Risk
		}
	}
	for _, d := range b.DatasetsRead {
		if o, ok := c.LookupDataset(d); ok && o.Risk > risk {
			risk = o.Risk
		}
	}
	if b.Notify {
		if o, ok := c.functionFor("notify"); ok && o.Risk > risk {
			risk = o.Risk
		}
	}
	return risk
}

// functionFor is the core_api function that checks manifest capability capability (notify -> notify_send).
func (c *Catalog) functionFor(capability string) (Object, bool) {
	for _, o := range c.Functions() {
		if o.Capability == capability {
			return o, true
		}
	}
	return Object{}, false
}

var (
	profileIDRe = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	bundleIDRe  = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)
	profileRef  = regexp.MustCompile(`^([a-z][a-z0-9_]*)@([1-9][0-9]*)$`)
)

// ProfilesFrom decodes and validates profiles.yaml strictly against catalog c.
func ProfilesFrom(raw []byte, c *Catalog) (*ProfileSet, error) {
	var s ProfileSet
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("core-api profiles: %w", err)
	}
	if err := s.validate(c); err != nil {
		return nil, err
	}
	return &s, nil
}

func (s *ProfileSet) validate(c *Catalog) error {
	var errs []error
	bad := func(f string, a ...any) { errs = append(errs, fmt.Errorf("core-api profiles: "+f, a...)) }
	if s.ProfilesVersion != 1 {
		bad("profiles_version %d is not supported", s.ProfilesVersion)
	}
	if len(s.Profiles) == 0 {
		bad("no profiles")
	}
	refs := map[string]bool{}
	grants := map[string]string{} // bundle id -> its grants, identical in every profile
	for _, p := range s.Profiles {
		at := p.Ref()
		if !profileIDRe.MatchString(p.ID) || p.Version < 1 {
			bad("invalid profile %q", at)
		}
		if refs[at] {
			bad("%s: duplicate profile version", at)
		}
		refs[at] = true
		if strings.TrimSpace(p.Summary) == "" {
			bad("%s: summary is required", at)
		}
		if !riskRe.MatchString(p.MaxRisk) || p.MaxRisk > MaxBundleRisk {
			bad("%s: max_risk %q must be L0..%s (L3+ is declared explicitly, never in a profile)", at, p.MaxRisk, MaxBundleRisk)
		}
		if len(p.Bundles) == 0 {
			bad("%s: no bundles", at)
		}
		seen := map[string]bool{}
		for _, b := range p.Bundles {
			bat := at + " " + b.ID
			if !bundleIDRe.MatchString(b.ID) {
				bad("%s: invalid bundle id", bat)
			}
			if seen[b.ID] {
				bad("%s: duplicate bundle", bat)
			}
			seen[b.ID] = true
			if _, ok := s.Unsupported[b.ID]; ok {
				bad("%s: also listed in unsupported", bat)
			}
			if strings.TrimSpace(b.Summary) == "" {
				bad("%s: summary is required", bat)
			}
			if len(b.CoreRead) == 0 && !b.Notify && len(b.DatasetsRead) == 0 {
				bad("%s: grants nothing", bat)
			}
			vs := map[string]bool{}
			for _, v := range b.CoreRead {
				o, ok := c.Lookup(v)
				switch {
				case !ok || o.Kind != KindView:
					bad("%s: core_read %q is not a core_api view of the catalog", bat, v)
				case vs[v]:
					bad("%s: core_read %q listed twice", bat, v)
				case o.Risk > MaxBundleRisk:
					bad("%s: core_read %q is risk %s: L3+ is never part of a bundle (declare it in capabilities.core_read)", bat, v, o.Risk)
				case o.Lifecycle.Status == StatusDeprecated:
					bad("%s: core_read %q is deprecated", bat, v)
				}
				vs[v] = true
			}
			ds := map[string]bool{}
			for _, d := range b.DatasetsRead {
				o, ok := c.LookupDataset(d)
				switch {
				case !ok:
					bad("%s: datasets_read %q is not a dataset of the catalog", bat, d)
				case ds[d]:
					bad("%s: datasets_read %q listed twice", bat, d)
				case o.Risk > MaxBundleRisk:
					bad("%s: datasets_read %q is risk %s: L3+ is never part of a bundle", bat, d, o.Risk)
				case o.Lifecycle.Status == StatusDeprecated:
					bad("%s: datasets_read %q is deprecated", bat, d)
				}
				ds[d] = true
			}
			if b.Notify {
				if _, ok := c.functionFor("notify"); !ok {
					bad("%s: notify needs the catalog function that checks capabilities.notify", bat)
				}
			}
			if r := b.Risk(c); r > p.MaxRisk {
				bad("%s: grants risk %s above the profile's max_risk %s", bat, r, p.MaxRisk)
			}
			key := b.grantKey()
			if prev, ok := grants[b.ID]; ok && prev != key {
				bad("%s: bundle %s grants something else in another profile (a bundle id means the same grants everywhere)", bat, b.ID)
			}
			grants[b.ID] = key
		}
	}
	for k, hint := range s.Unsupported {
		if !bundleIDRe.MatchString(k) || strings.TrimSpace(hint) == "" {
			bad("unsupported %q: invalid name or empty hint", k)
		}
	}
	return errors.Join(errs...)
}

func (b Bundle) grantKey() string {
	v := slices.Clone(b.CoreRead)
	slices.Sort(v)
	d := slices.Clone(b.DatasetsRead)
	slices.Sort(d)
	return strings.Join(v, ",") + "|" + strconv.FormatBool(b.Notify) + "|" + strings.Join(d, ",")
}

var defaultProfiles = mustParseProfiles()

func mustParseProfiles() *ProfileSet {
	s, err := ProfilesFrom(rawProfiles, defaultCatalog)
	if err != nil { // the embedded file is checked by this package's tests: unreachable in a tested build
		panic(err)
	}
	return s
}

// Profiles is the embedded profile set. Callers must not modify it.
func Profiles() *ProfileSet { return defaultProfiles }

// Lookup returns the profile of ref ("<id>@<version>"). The version is mandatory: a bare id would follow the newest
// version and gain rights silently on an upgrade (plan v2 §2.2).
func (s *ProfileSet) Lookup(ref string) (Profile, error) {
	m := profileRef.FindStringSubmatch(ref)
	if m == nil {
		hint := ""
		if profileIDRe.MatchString(ref) {
			if latest, ok := s.latest(ref); ok {
				hint = fmt.Sprintf(" (e.g. %s)", latest.Ref())
			}
		}
		return Profile{}, fmt.Errorf("profile %q must be <profile>@<version>%s: a profile is pinned to a version", ref, hint)
	}
	for _, p := range s.Profiles {
		if p.Ref() == ref {
			return p, nil
		}
	}
	return Profile{}, fmt.Errorf("profile %q does not exist (known: %s)", ref, strings.Join(s.Refs(), ", "))
}

func (s *ProfileSet) latest(id string) (Profile, bool) {
	var out Profile
	for _, p := range s.Profiles {
		if p.ID == id && p.Version > out.Version {
			out = p
		}
	}
	return out, out.Version > 0
}

// Refs are the "<id>@<version>" of every profile, in file order.
func (s *ProfileSet) Refs() []string {
	out := make([]string, 0, len(s.Profiles))
	for _, p := range s.Profiles {
		out = append(out, p.Ref())
	}
	return out
}

// BundleIDs are the ids of every bundle of every profile, sorted and deduplicated.
func (s *ProfileSet) BundleIDs() []string {
	var out []string
	for _, p := range s.Profiles {
		out = append(out, p.BundleIDs()...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// UseError explains why bundle id cannot be used in profile p ("" when it can).
func (s *ProfileSet) UseError(p Profile, id string) string {
	if _, ok := p.Bundle(id); ok {
		return ""
	}
	if hint, ok := s.Unsupported[id]; ok {
		return fmt.Sprintf("%q is not a bundle: %s", id, hint)
	}
	for _, o := range s.Profiles {
		if _, ok := o.Bundle(id); ok {
			return fmt.Sprintf("%q is not in profile %s (it is in %s; bundles of %s: %s)", id, p.Ref(), o.Ref(), p.Ref(),
				strings.Join(p.BundleIDs(), ", "))
		}
	}
	return fmt.Sprintf("%q is not a bundle of profile %s (bundles: %s)", id, p.Ref(), strings.Join(p.BundleIDs(), ", "))
}
