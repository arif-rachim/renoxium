package files

import (
	"bytes"
	"errors"
	"testing"
)

// glb is a minimal binary glTF 2.0 header and JSON chunk.
func glb(size int) []byte {
	b := make([]byte, size)
	copy(b, []byte{'g', 'l', 'T', 'F', 2, 0, 0, 0})
	copy(b[12:], []byte{0, 0, 0, 0, 'J', 'S', 'O', 'N'})
	return b
}

func TestGLBModelsAreAccepted(t *testing.T) {
	if got := Detect(glb(64)); got != ModelGLB {
		t.Fatalf("Detect = %q", got)
	}
	// glTF 1.0 and look-alikes are not.
	old := glb(64)
	old[4] = 1
	if Detect(old) == ModelGLB || IsImage(ModelGLB) || !IsImage("image/png") {
		t.Fatal("wrong detection")
	}
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := s.PutImage(bytes.NewReader(glb(2 << 20)))
	if err != nil || b.ContentType != ModelGLB || b.Ext() != "glb" || b.Size != 2<<20 {
		t.Fatalf("put: %+v %v", b, err)
	}
	if _, _, err := s.PutImage(bytes.NewReader(glb(MaxSize + 1))); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("over %d MB: %v", MaxSize>>20, err)
	}
}
