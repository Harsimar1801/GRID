package sandbox

import (
	"archive/tar"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestDatasetPayloadIntegrity(t *testing.T) {
	data := []byte("benign payload")
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if _, e := datasetContext([]byte("changed"), digest); e == nil {
		t.Fatal("accepted modified payload")
	}
	buf, e := datasetContext(data, digest)
	if e != nil {
		t.Fatal(e)
	}
	tr := tar.NewReader(buf)
	header, e := tr.Next()
	if e != nil || header.Name != "Dockerfile" {
		t.Fatal(e)
	}
	body, e := io.ReadAll(tr)
	if e != nil || !strings.HasPrefix(string(body), "FROM scratch\n") || !strings.Contains(string(body), "USER 65532:65532") {
		t.Fatal("unsafe build")
	}
	header, e = tr.Next()
	if e != nil || header.Name != "grid-lines" || header.Mode != 0555 {
		t.Fatal(e)
	}
	if _, e = tr.Next(); e != io.EOF {
		t.Fatal("unexpected context files")
	}
}
