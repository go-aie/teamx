package delivery

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

const Contract = "delivery/v1"

type Dependency struct {
	RuntimeSHA256         string `json:"runtime_sha256,omitempty"`
	Version               string `json:"version"`
	ExpectedVersion       string `json:"expected_version"`
	ExpectedVersionPrefix string `json:"expected_version_prefix"`
}
type SRTRuntime struct {
	Version          string `json:"version"`
	LockSHA256       string `json:"npm_lock_sha256"`
	RuntimeSHA256    string `json:"runtime_sha256"`
	Contract         string `json:"contract"`
	DefaultExecution string `json:"default_execution"`
}
type Manifest struct {
	ExecutionRuntimes struct {
		SRT *SRTRuntime `json:"srt,omitempty"`
	} `json:"execution_runtimes"`
	SchemaVersion int    `json:"schema_version"`
	Version       string `json:"version"`
	Target        string `json:"target"`
	Profile       string `json:"profile"`
	Channel       string `json:"channel"`
	Source        struct {
		Commit string `json:"commit"`
		Dirty  bool   `json:"dirty"`
	} `json:"source"`
	Composition  *Composition          `json:"composition,omitempty"`
	Delivery     *Plan                 `json:"delivery,omitempty"`
	Dependencies map[string]Dependency `json:"dependencies"`
	Build        *struct {
		SchemaVersion   int         `json:"schema_version"`
		Contract        string      `json:"packaging_contract"`
		Composition     Composition `json:"composition"`
		RecordDirectory string      `json:"record_directory"`
		RecipeSHA256    string      `json:"recipe_sha256"`
		RecordSHA256    string      `json:"build_record_sha256"`
		BinarySHA256    string      `json:"binary_sha256"`
		Programs        []struct {
			Destination    string `json:"destination"`
			PackagedSHA256 string `json:"packaged_sha256"`
			CompiledSHA256 string `json:"compiled_sha256"`
		} `json:"programs"`
	} `json:"build,omitempty"`
}

func Read(root string) (Manifest, error) {
	var m Manifest
	f, err := os.Open(filepath.Join(root, "manifest.json"))
	if err != nil {
		return m, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 8<<20))
	var raw json.RawMessage
	if err := d.Decode(&raw); err != nil {
		return m, err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return m, errors.New("invalid manifest trailing data")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return m, err
	}
	for _, key := range []string{"composition", "delivery", "build"} {
		if value, ok := fields[key]; ok && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return m, fmt.Errorf("invalid null %s", key)
		}
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, err
	}
	// Historical manifests without composition retain their original consumer's
	// validation. A partial new contract cannot borrow that legacy interpretation.
	if m.Composition == nil {
		if m.Build != nil || m.Delivery != nil {
			return m, errors.New("delivery/build requires composition")
		}
		return m, nil
	}
	return m, m.Validate()
}
func (m Manifest) Validate() error {
	if m.Composition == nil {
		return errors.New("missing composition")
	}
	p, err := Resolve(m.Profile, m.Composition)
	if err != nil {
		return err
	}
	if m.SchemaVersion != 1 || m.Build == nil || m.Build.SchemaVersion != 1 || !reflect.DeepEqual(*m.Composition, m.Build.Composition) {
		return errors.New("unknown or inconsistent manifest composition/build")
	}
	if m.Build.Contract != Contract && !(m.Build.Contract == "legacy-full/v1" && m.Composition.Default) {
		return errors.New("unknown packaging contract")
	}
	if m.Build.Contract == Contract && m.Delivery == nil {
		return errors.New("missing delivery projection")
	}
	if m.Delivery != nil && !reflect.DeepEqual(p, *m.Delivery) {
		return errors.New("delivery projection mismatch")
	}
	return m.CheckDependencies(p)
}
func (m Manifest) CheckDependencies(p Plan) error {
	names := make([]string, 0, len(m.Dependencies))
	for name := range m.Dependencies {
		names = append(names, name)
	}
	slices.Sort(names)
	expected := slices.Clone(p.BundledDependencies)
	slices.Sort(expected)
	if !slices.Equal(names, expected) {
		return errors.New("manifest dependencies differ from delivery selection")
	}
	return nil
}

func ServiceProfile(profile string) bool {
	return len(policy.ProductDefaults[profile].ServiceTargets) != 0
}

func ServiceTarget(profile, target string) bool {
	return slices.Contains(policy.ProductDefaults[profile].ServiceTargets, target)
}

// Distribution channels and migrations require separate approval. A product
// may ship an installable archive without participating in either.
func (m Manifest) OnlineUpgrade() bool {
	return (m.Profile == "standard" || m.Profile == "opencsg") && m.ServiceArchive() && IsProductDefault(m.Profile, m.Identity())
}

func HistoricalMigrationTarget(profile string) bool {
	return (profile == "standard" || profile == "opencsg") && ServiceProfile(profile)
}

// Only standard predates the composition and build records.
func (m Manifest) ServiceArchive() bool {
	return ServiceTarget(m.Profile, m.Target) && (m.Profile == "standard" || m.Composition != nil)
}

func (m Manifest) Identity() Composition {
	if m.Composition != nil {
		return *m.Composition
	}
	return DefaultComposition()
}

// The file inventory protects the whole archive. These checks additionally
// require selected helpers/CLIs and reject extra platform supply even when a
// self-consistent inventory has been recomputed for the wrong package.
func (m Manifest) CheckFiles(root string) error {
	p, err := Resolve(m.Profile, m.Composition)
	if err != nil {
		return err
	}
	executables := []string{"start", "bin/teamx", "bin/dsh", "runtime/node/bin/node"}
	for _, program := range p.Programs {
		executables = append(executables, program.Destination)
	}
	for _, name := range p.BundledDependencies {
		if name != "node" && name != "dsh" {
			executables = append(executables, "bin/"+name)
		}
	}
	for _, path := range executables {
		info, err := os.Stat(filepath.Join(root, path))
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			return fmt.Errorf("missing executable: %s", path)
		}
	}
	for _, entry := range policy.Platforms {
		for _, program := range entry.Programs {
			if err := checkPresence(root, program.Destination, slices.ContainsFunc(p.Programs, func(v Program) bool { return v.Destination == program.Destination })); err != nil {
				return err
			}
		}
		if entry.Dependency == "" {
			continue
		}
		runtime := entry.Dependency
		if runtime == "lark-cli" {
			runtime = "lark"
		}
		for _, path := range []string{"bin/" + entry.Dependency, "runtime/" + runtime} {
			if err := checkPresence(root, path, slices.Contains(p.BundledDependencies, entry.Dependency)); err != nil {
				return err
			}
		}
	}
	if m.Build == nil {
		return errors.New("missing build evidence")
	}
	expected := append([]string{"bin/teamx"}, programDestinations(p.Programs)...)
	slices.Sort(expected)
	actual := []string{}
	for _, program := range m.Build.Programs {
		actual = append(actual, program.Destination)
		// Validate the allowlist before reading paths from the manifest.
		if !slices.Contains(expected, program.Destination) {
			return errors.New("unexpected build program")
		}
		if err := checkDigest(root, program.Destination, program.PackagedSHA256); err != nil {
			return err
		}
		if program.Destination == "bin/teamx" && program.CompiledSHA256 != m.Build.BinarySHA256 {
			return errors.New("compiled TeamX digest mismatch")
		}
	}
	slices.Sort(actual)
	if !slices.Equal(expected, actual) {
		return errors.New("build helper plan mismatch")
	}
	if m.Build.RecordDirectory != "share/teamx/build" {
		return errors.New("unknown Build record directory")
	}
	for file, sum := range map[string]string{"recipe.json": m.Build.RecipeSHA256, "record.json": m.Build.RecordSHA256} {
		if err := checkDigest(root, m.Build.RecordDirectory+"/"+file, sum); err != nil {
			return err
		}
	}
	// Every association in the preserved link must agree with the manifest's
	// Build projection, including source and metadata fields owned by the builder.
	manifestRaw, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		return err
	}
	var manifestFields struct {
		Build map[string]any `json:"build"`
	}
	if err := json.Unmarshal(manifestRaw, &manifestFields); err != nil {
		return err
	}
	linkRaw, err := os.ReadFile(filepath.Join(root, m.Build.RecordDirectory, "manifest-link.json"))
	if err != nil {
		return err
	}
	var link map[string]any
	if err := json.Unmarshal(linkRaw, &link); err != nil {
		return err
	}
	for key, value := range link {
		if !reflect.DeepEqual(value, manifestFields.Build[key]) {
			return errors.New("packaged Build link mismatch")
		}
	}
	var association struct {
		SchemaVersion int         `json:"schema_version"`
		Composition   Composition `json:"composition"`
		Profile       string      `json:"profile"`
		Target        string      `json:"target"`
		Channel       string      `json:"channel"`
		Metadata      struct {
			Version string `json:"version"`
			Commit  string `json:"commit"`
			Dirty   bool   `json:"dirty"`
		} `json:"metadata"`
	}
	if json.Unmarshal(linkRaw, &association) != nil || association.SchemaVersion != 1 || !reflect.DeepEqual(association.Composition, *m.Composition) || association.Profile != m.Profile || association.Target != m.Target || association.Channel != m.Channel || association.Metadata.Version != m.Version || association.Metadata.Commit != m.Source.Commit || association.Metadata.Dirty != m.Source.Dirty {
		return errors.New("packaged Build identity mismatch")
	}
	var sdk struct {
		BinarySHA256    string            `json:"binarySHA256"`
		GeneratedSHA256 map[string]string `json:"generatedSHA256"`
	}
	raw, err := os.ReadFile(filepath.Join(root, m.Build.RecordDirectory, "record.json"))
	if err != nil {
		return err
	}
	if json.Unmarshal(raw, &sdk) != nil || sdk.BinarySHA256 != m.Build.BinarySHA256 || sdk.GeneratedSHA256 == nil {
		return errors.New("packaged SDK digest mismatch")
	}
	if m.Composition.SchemaVersion == 2 {
		var recipe struct {
			Composition Composition `json:"composition"`
			Generator   string      `json:"generator_version"`
		}
		raw, err := os.ReadFile(filepath.Join(root, m.Build.RecordDirectory, "recipe.json"))
		if err != nil {
			return err
		}
		if json.Unmarshal(raw, &recipe) != nil || !reflect.DeepEqual(recipe.Composition, *m.Composition) || recipe.Generator != "teamx.main/v2" || sdk.GeneratedSHA256["main.go"] == "" {
			return errors.New("packaged application recipe mismatch")
		}
	}
	for path, sum := range sdk.GeneratedSHA256 {
		if filepath.IsAbs(path) || strings.ContainsAny(path, "\\") || slices.Contains(strings.Split(path, "/"), "..") {
			return errors.New("unsafe generated Build path")
		}
		if err := checkDigest(root, m.Build.RecordDirectory+"/project/"+path, sum); err != nil {
			return err
		}
	}

	return nil
}
func programDestinations(programs []Program) []string {
	var paths []string
	for _, p := range programs {
		paths = append(paths, p.Destination)
	}
	return paths
}
func checkPresence(root, path string, want bool) error {
	_, err := os.Lstat(filepath.Join(root, path))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if (err == nil) != want {
		return fmt.Errorf("delivery supply mismatch: %s", path)
	}
	return nil
}
func checkDigest(root, path, sum string) error {
	f, err := os.Open(filepath.Join(root, path))
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return fmt.Errorf("packaged digest mismatch: %s", path)
	}
	return nil
}

func (m Manifest) CheckHelpers(root string) error {
	if err := m.Validate(); err != nil {
		return err
	}
	p, err := Resolve(m.Profile, m.Composition)
	if err != nil {
		return err
	}
	expected := []string{}
	for _, program := range p.Programs {
		expected = append(expected, program.Destination)
	}
	actual := []string{}
	for _, program := range m.Build.Programs {
		if program.Destination == "bin/teamx" {
			continue
		}
		if !slices.Contains(expected, program.Destination) {
			return errors.New("unexpected helper program")
		}
		actual = append(actual, program.Destination)
		info, err := os.Stat(filepath.Join(root, program.Destination))
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			return fmt.Errorf("missing executable: %s", program.Destination)
		}
		if err := checkDigest(root, program.Destination, program.PackagedSHA256); err != nil {
			return err
		}
	}
	slices.Sort(expected)
	slices.Sort(actual)
	if !slices.Equal(expected, actual) {
		return errors.New("build helper plan mismatch")
	}
	return nil
}
