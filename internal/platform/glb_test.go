package platform_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/files"
)

// upload_file (AddAsset) takes a .glb 3D model, served as model/gltf-binary
// with the same long cache as images; image columns (AddFile, the admin
// panel) still take images only.
func TestGLBModelsAreServed(t *testing.T) {
	p := newPlatform(t)
	if _, err := p.CreateApp("usr_test", "t-model"); err != nil {
		t.Fatal(err)
	}
	model := make([]byte, 4096)
	copy(model, []byte{'g', 'l', 'T', 'F', 2, 0, 0, 0})
	copy(model[12:], []byte{0, 0, 0, 0, 'J', 'S', 'O', 'N'})
	if _, err := p.AddFile("t-model", bytes.NewReader(model)); !errors.Is(err, files.ErrImageType) {
		t.Fatalf("image upload took a model: %v", err)
	}
	info, err := p.AddAsset("t-model", bytes.NewReader(model))
	if err != nil || info.ContentType != "model/gltf-binary" || !strings.HasSuffix(info.URL, ".glb") {
		t.Fatalf("asset: %+v %v", info, err)
	}
	r := do(t, p, "GET", "t-model.renoxium.test", info.URL, nil)
	if r.status != 200 || r.header.Get("Content-Type") != "model/gltf-binary" || r.header.Get("Cache-Control") != "public, max-age=31536000, immutable" ||
		r.header.Get("X-Content-Type-Options") != "nosniff" || len(r.body) != len(model) {
		t.Fatalf("serve: %d %v %d bytes", r.status, r.header, len(r.body))
	}
	// Images still go both ways; anything else is refused by both.
	if _, err := p.AddAsset("t-model", strings.NewReader("<html>")); !errors.Is(err, files.ErrType) || !strings.Contains(err.Error(), ".glb") {
		t.Fatalf("html as asset: %v", err)
	}
}
