package content

import "testing"

func TestLoadDir(t *testing.T) {
	b := LoadForTest(t)
	if b.Profile.Name != "Benjamin" {
		t.Fatalf("Name = %q", b.Profile.Name)
	}
	if len(b.Knowledge.Documents) == 0 {
		t.Fatal("expected knowledge documents")
	}
	if b.Audiences.Len() == 0 {
		t.Fatal("expected audiences")
	}
}
