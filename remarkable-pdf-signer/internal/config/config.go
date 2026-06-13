// Package config loads the rmsign configuration from a JSON file.
//
// On the reMarkable Paper Pro the config lives at
// /home/root/.config/rmsign/config.json and must be readable only by root,
// because it contains the PKCS#12 password used to unlock the signing key.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// DefaultPath is where rmsign looks for its config on the device.
const DefaultPath = "/home/root/.config/rmsign/config.json"

// Signature describes the visible appearance and metadata of the signature.
type Signature struct {
	// Name, Reason, Location and Contact are embedded in the PKCS#7 signature
	// dictionary and rendered into the visible stamp.
	Name     string `json:"name"`
	Reason   string `json:"reason"`
	Location string `json:"location"`
	Contact  string `json:"contact"`

	// Visible toggles the on-page stamp. The cryptographic signature is always
	// applied; this only controls whether a visible appearance is drawn.
	Visible bool `json:"visible"`

	// Page is the 1-based page number the stamp is drawn on. 0 means last page.
	Page int `json:"page"`

	// Rect is the stamp rectangle in PDF points: [llx, lly, urx, ury],
	// measured from the bottom-left of the page.
	Rect [4]float64 `json:"rect"`

	// ImagePath is an optional PNG/JPEG drawn inside the stamp rectangle
	// (e.g. a scanned handwritten signature). Empty means text-only.
	ImagePath string `json:"image_path"`
}

// Config is the full rmsign configuration.
type Config struct {
	// PKCS12Path points at the imported certificate bundle (cert + private key
	// + chain). Import it beforehand, e.g. via scp to the device.
	PKCS12Path string `json:"pkcs12_path"`

	// PKCS12Password unlocks the bundle. Stored here so signing is one tap.
	PKCS12Password string `json:"pkcs12_password"`

	// InputDir is scanned for *.pdf files to offer in the UI picker.
	InputDir string `json:"input_dir"`

	// OutputDir is where signed PDFs are written. Empty means alongside the
	// source file with a "-signed" suffix.
	OutputDir string `json:"output_dir"`

	// TSAURL is an optional RFC-3161 timestamp authority for a trusted
	// signing time. Empty disables timestamping.
	TSAURL string `json:"tsa_url"`

	Signature Signature `json:"signature"`
}

// Load reads and validates the config at path. If path is empty, DefaultPath
// is used.
func Load(path string) (*Config, error) {
	if path == "" {
		path = DefaultPath
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config %s: %w", path, err)
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("parsing config %s: %w", path, err)
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	c.applyDefaults()
	return &c, nil
}

func (c *Config) validate() error {
	if c.PKCS12Path == "" {
		return fmt.Errorf("pkcs12_path is required")
	}
	if _, err := os.Stat(c.PKCS12Path); err != nil {
		return fmt.Errorf("pkcs12_path %q: %w", c.PKCS12Path, err)
	}
	if c.InputDir == "" {
		return fmt.Errorf("input_dir is required")
	}
	return nil
}

func (c *Config) applyDefaults() {
	if c.Signature.Rect == [4]float64{} {
		// A sensible default stamp box in the bottom-right of an A4 page.
		c.Signature.Rect = [4]float64{360, 40, 560, 110}
	}
}

// OutputPath returns where the signed version of src should be written.
func (c *Config) OutputPath(src string) string {
	base := filepath.Base(src)
	ext := filepath.Ext(base)
	name := base[:len(base)-len(ext)] + "-signed" + ext
	if c.OutputDir != "" {
		return filepath.Join(c.OutputDir, name)
	}
	return filepath.Join(filepath.Dir(src), name)
}
