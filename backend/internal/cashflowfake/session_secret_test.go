package cashflowfake

import (
	"testing"

	"investments-portfolio-manager/backend/internal/config"
)

func TestFakeSessionSecretPassesCheck(t *testing.T) {
	if err := config.CheckSessionSecret(fakeJWTSecret); err != nil {
		t.Fatalf("fake session secret refused: %v", err)
	}
}
