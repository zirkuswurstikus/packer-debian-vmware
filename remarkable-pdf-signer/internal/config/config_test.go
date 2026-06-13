package config

import "testing"

func TestOutputPath(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		src  string
		want string
	}{
		{"alongside", Config{}, "/home/root/in/doc.pdf", "/home/root/in/doc-signed.pdf"},
		{"outputdir", Config{OutputDir: "/out"}, "/home/root/in/doc.pdf", "/out/doc-signed.pdf"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.cfg.OutputPath(tt.src); got != tt.want {
				t.Errorf("OutputPath(%q) = %q, want %q", tt.src, got, tt.want)
			}
		})
	}
}
