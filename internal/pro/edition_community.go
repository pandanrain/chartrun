//go:build !pro

package pro

import "github.com/pandanrain/chartrun/internal/license"

const Edition = "community"

// Gate evaluates whether a Pro feature is enabled in this binary.
type Gate struct{}

// NewGate constructs a Community edition gate (all Pro features disabled).
func NewGate(_ string, _ string) (*Gate, error) {
	return &Gate{}, nil
}

func (g *Gate) IsPro() bool                    { return false }
func (g *Gate) Allow(_ string) bool            { return false }
func (g *Gate) Claims() *license.Claims        { return nil }
func (g *Gate) Status() map[string]any {
	return map[string]any{
		"edition": Edition,
		"pro":     false,
		"features": []string{},
	}
}
