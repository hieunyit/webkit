package backend

import (
	"os"
	"testing"
)

func TestTemp(t *testing.T) { _, _ = os.MkdirTemp("", "x") }
